package daemon

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/internal/store"
	"github.com/xinghe98/skein/internal/worktree"
	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	resumeTokenMemKey      = "resume_token"
	resumeTokenKeyPrefix   = "resume_token:"
	handoffCursorKeyPrefix = "handoff_cursor:"
	pendingHandoffMemKey   = "pending_handoff"
	forkBaseSeqMemKey      = "fork_base_seq"
	mergeBackCursorMemKey  = "merge_back_cursor"
)

func isInternalMemoryKey(key string) bool {
	k := strings.TrimSpace(key)
	switch k {
	case resumeTokenMemKey, pendingHandoffMemKey, forkBaseSeqMemKey, mergeBackCursorMemKey:
		return true
	}
	return strings.HasPrefix(k, resumeTokenKeyPrefix) || strings.HasPrefix(k, handoffCursorKeyPrefix)
}

func resumeTokenKeyForHarness(harness protocol.HarnessKind) string {
	return resumeTokenKeyPrefix + string(harness)
}

func handoffCursorKeyForHarness(harness protocol.HarnessKind) string {
	return handoffCursorKeyPrefix + string(harness)
}

type turnState struct {
	turnID             string
	prompt             string
	attachments        []protocol.ContextAttachment
	clientMsgID        string
	hadPendingHandoff  bool
	logMu              sync.Mutex
	turnStartedEmitted bool
}

type steerState struct {
	turnID             string
	instruction        string
	annotations        []protocol.InlineAnnotation
	clientMsgID        string
	logMu              sync.Mutex
	turnSteeredEmitted bool
}

type queuedTurn struct {
	queueID     string
	prompt      string
	attachments []protocol.ContextAttachment
	createdAt   time.Time
}

type liveSession struct {
	sessionID    string
	projectID    string
	worktreeID   string
	worktreePath string
	harness      protocol.HarnessKind
	handle       adapter.SessionHandle

	mu               sync.Mutex
	activeTurn       *turnState
	pendingSteer     *steerState
	queuedTurns      []queuedTurn
	dispatchingCount int
	abortedTurns     map[string]struct{}
	toolKinds        map[string]string
	lastDiffPatch    string
	hasDiffBaseline  bool

	diffMu sync.Mutex
}

// Orchestrator manages registered harness drivers, live SessionHandles, per-session
// event persistence + fanout, lazy ResumeToken restoration, and automatic Git diff refreshes.
type Orchestrator struct {
	hostID          string
	store           *store.Store
	hub             *EventHub
	approvals       *ApprovalQueue
	worktreeMgr     *worktree.Manager
	binaryOverrides map[string]string

	driversMu   sync.RWMutex
	driverOrder []protocol.HarnessKind
	drivers     map[protocol.HarnessKind]adapter.Driver

	liveMu  sync.RWMutex
	live    map[string]*liveSession
	busyOps map[string]string

	bgCtx    context.Context
	bgCancel context.CancelFunc
	bgWG     sync.WaitGroup
}

// OrchestratorConfig configures a Session Orchestrator instance.
type OrchestratorConfig struct {
	HostID          string
	Store           *store.Store
	Hub             *EventHub
	Approvals       *ApprovalQueue
	WorktreeMgr     *worktree.Manager
	Drivers         []adapter.Driver
	BinaryOverrides map[string]string
}

// NewOrchestrator constructs an Orchestrator and registers all supplied harness drivers.
func NewOrchestrator(cfg OrchestratorConfig) *Orchestrator {
	bgCtx, bgCancel := context.WithCancel(context.Background())
	overrides := make(map[string]string, len(cfg.BinaryOverrides))
	for k, v := range cfg.BinaryOverrides {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			overrides[strings.ToLower(strings.TrimSpace(k))] = trimmed
		}
	}
	o := &Orchestrator{
		hostID:          cfg.HostID,
		store:           cfg.Store,
		hub:             cfg.Hub,
		approvals:       cfg.Approvals,
		worktreeMgr:     cfg.WorktreeMgr,
		binaryOverrides: overrides,
		drivers:         make(map[protocol.HarnessKind]adapter.Driver),
		live:            make(map[string]*liveSession),
		busyOps:         make(map[string]string),
		bgCtx:           bgCtx,
		bgCancel:        bgCancel,
	}
	for _, d := range cfg.Drivers {
		o.RegisterDriver(d)
	}
	if o.approvals != nil {
		o.approvals.SetWorkspaceResolver(o.resolveApprovalWorkspace)
	}
	return o
}

// Approvals returns the ApprovalQueue bound to this Orchestrator.
func (o *Orchestrator) Approvals() *ApprovalQueue {
	return o.approvals
}

// RegisterDriver installs or replaces a harness Driver by its Kind().
func (o *Orchestrator) RegisterDriver(d adapter.Driver) {
	if d == nil {
		return
	}
	kind := d.Kind()
	o.driversMu.Lock()
	if _, exists := o.drivers[kind]; !exists {
		o.driverOrder = append(o.driverOrder, kind)
	}
	o.drivers[kind] = d
	o.driversMu.Unlock()
}

// ProbeAll probes all registered harness drivers and returns their availability and capability metadata.
func (o *Orchestrator) ProbeAll(ctx context.Context) []protocol.HarnessInfo {
	o.driversMu.RLock()
	ordered := make([]adapter.Driver, 0, len(o.driverOrder))
	for _, k := range o.driverOrder {
		if d, ok := o.drivers[k]; ok {
			ordered = append(ordered, d)
		}
	}
	o.driversMu.RUnlock()

	if len(ordered) == 0 {
		return []protocol.HarnessInfo{}
	}

	results := make([]protocol.HarnessInfo, len(ordered))
	var wg sync.WaitGroup
	for i, drv := range ordered {
		wg.Add(1)
		go func(idx int, d adapter.Driver) {
			defer wg.Done()
			probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			info, err := d.Probe(probeCtx)
			if info.Kind == "" {
				info.Kind = d.Kind()
			}
			if err != nil {
				info.Available = false
			}
			results[idx] = info
		}(i, drv)
	}
	wg.Wait()
	return results
}

type sessionLaunchSpec struct {
	params             protocol.CreateSessionParams
	proj               *protocol.Project
	wtResolved         bool
	wtID               string
	wtPath             string
	wtInfo             *protocol.WorktreeInfo
	drv                adapter.Driver
	parentSessionID    string
	parentResumeToken  string
	forkStarter        adapter.SessionForkStarter
	forkSourceToken    string
	resumeToken        string
	cloneParentUpToSeq uint64
	isCrossHarnessFork bool
	isGoalHandoff      bool
	portableHandoff    string
}

// beginExclusiveSessionOp atomically guards a session against concurrent exclusive
// lifecycle operations (fork, set_harness, move_worktree, merge_back) and active turns,
// maintaining strict lock hierarchy o.liveMu -> ls.mu.
func (o *Orchestrator) beginExclusiveSessionOp(sessionID, op string) (func(), error) {
	o.liveMu.Lock()
	defer o.liveMu.Unlock()

	if existing := o.busyOps[sessionID]; existing != "" {
		return nil, protocol.NewRPCError(
			protocol.CodeConflict,
			protocol.ErrSessionBusy,
			fmt.Sprintf("session is busy (%s in progress)", existing),
			map[string]any{"session_id": sessionID, "operation": existing},
		)
	}
	if ls, ok := o.live[sessionID]; ok && ls != nil {
		ls.mu.Lock()
		if ls.activeTurn != nil {
			busyTurn := ls.activeTurn.turnID
			ls.mu.Unlock()
			return nil, protocol.NewRPCError(
				protocol.CodeConflict,
				protocol.ErrSessionBusy,
				fmt.Sprintf("cannot %s session while a turn is active", op),
				map[string]any{"session_id": sessionID, "turn_id": busyTurn},
			)
		}
		ls.mu.Unlock()
	}

	if o.busyOps == nil {
		o.busyOps = make(map[string]string)
	}
	o.busyOps[sessionID] = op

	var once sync.Once
	release := func() {
		once.Do(func() {
			o.liveMu.Lock()
			if o.busyOps[sessionID] == op {
				delete(o.busyOps, sessionID)
			}
			o.liveMu.Unlock()
		})
	}
	return release, nil
}

func generateAutoWorktreeBranch() (string, error) {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("daemon: generate branch name: %w", err)
	}
	return "skein/" + hex.EncodeToString(b[:]), nil
}

func (o *Orchestrator) createAutoWorktree(ctx context.Context, proj protocol.Project, branch, baseBranch string) (protocol.WorktreeInfo, error) {
	if o.worktreeMgr == nil {
		return protocol.WorktreeInfo{}, protocol.NewRPCError(
			protocol.CodeCapabilityUnsupported,
			protocol.ErrCapabilityUnsupported,
			"worktree manager is unavailable",
			nil,
		)
	}

	branch = strings.TrimSpace(branch)
	if branch == "" {
		var err error
		branch, err = generateAutoWorktreeBranch()
		if err != nil {
			return protocol.WorktreeInfo{}, err
		}
	}

	baseDir := filepath.Join(filepath.Dir(proj.RootPath), ".skein-worktrees")
	leaf := sanitizeWorktreeDirName(proj.Name + "-" + branch)
	wtDir := filepath.Join(baseDir, leaf)
	if _, statErr := os.Stat(wtDir); statErr == nil {
		suffix, err := randomPrefixedID("")
		if err != nil {
			return protocol.WorktreeInfo{}, err
		}
		wtDir = filepath.Join(baseDir, leaf+"-"+suffix[:6])
	}

	baseRef := strings.TrimSpace(baseBranch)
	if baseRef == "" {
		baseRef = strings.TrimSpace(proj.DefaultBranch)
	}

	wt, err := o.worktreeMgr.Create(ctx, worktree.CreateOptions{
		RepoRoot:    proj.RootPath,
		WorktreeDir: wtDir,
		Branch:      branch,
		BaseRef:     baseRef,
	})
	if err != nil {
		return protocol.WorktreeInfo{}, toRPCError(err)
	}
	wt.ProjectID = proj.ID
	if err := o.store.UpsertWorktree(ctx, wt); err != nil {
		cleanCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		_ = o.worktreeMgr.Remove(cleanCtx, proj.RootPath, wt.Path, true)
		cancel()
		return protocol.WorktreeInfo{}, err
	}
	return wt, nil
}

func (o *Orchestrator) rollbackAutoWorktree(repoRoot string, wt *protocol.WorktreeInfo) {
	if wt == nil {
		return
	}
	cleanCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if o.worktreeMgr != nil && strings.TrimSpace(repoRoot) != "" && strings.TrimSpace(wt.Path) != "" {
		_ = o.worktreeMgr.Remove(cleanCtx, repoRoot, wt.Path, true)
	}
	if o.store != nil && strings.TrimSpace(wt.ID) != "" {
		_ = o.store.DeleteWorktree(cleanCtx, wt.ID)
	}
}

// CreateSession initializes a new session, spawns its harness SessionHandle, persists
// initial state + ResumeToken, and emits EventSessionCreated. When params.CreateWorktree
// is true and params.WorktreeID is empty, a fresh isolated Git worktree is created first.
func (o *Orchestrator) CreateSession(ctx context.Context, params protocol.CreateSessionParams) (protocol.Session, error) {
	if params.CreateWorktree && strings.TrimSpace(params.WorktreeID) != "" {
		return protocol.Session{}, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			"worktree_id and create_worktree are mutually exclusive",
			nil,
		)
	}
	spec := sessionLaunchSpec{
		params: params,
	}
	var (
		createdAutoWT *protocol.WorktreeInfo
		autoRepoRoot  string
	)
	if params.CreateWorktree {
		if strings.TrimSpace(params.ProjectID) == "" {
			return protocol.Session{}, protocol.NewRPCError(
				protocol.CodeInvalidParams,
				protocol.ErrInvalidParams,
				"project_id is required",
				nil,
			)
		}
		if !params.Harness.Valid() || params.Harness == protocol.HarnessPTY {
			return protocol.Session{}, protocol.NewRPCError(
				protocol.CodeInvalidParams,
				protocol.ErrInvalidParams,
				fmt.Sprintf("unsupported structured session harness %q", params.Harness),
				map[string]any{"harness": string(params.Harness)},
			)
		}
		drv, ok := o.lookupDriver(params.Harness)
		if !ok {
			return protocol.Session{}, protocol.NewRPCError(
				protocol.CodeHarnessUnavailable,
				protocol.ErrHarnessUnavailable,
				fmt.Sprintf("no driver registered for harness %q", params.Harness),
				map[string]any{"harness": string(params.Harness)},
			)
		}
		proj, err := o.store.GetProject(ctx, params.ProjectID)
		if err != nil {
			return protocol.Session{}, err
		}
		wt, err := o.createAutoWorktree(ctx, proj, params.WorktreeBranch, params.BaseBranch)
		if err != nil {
			return protocol.Session{}, err
		}
		createdAutoWT = &wt
		autoRepoRoot = proj.RootPath
		params.WorktreeID = wt.ID
		spec.params = params
		spec.proj = &proj
		spec.wtResolved = true
		spec.wtID = wt.ID
		spec.wtPath = wt.Path
		spec.wtInfo = &wt
		spec.drv = drv
	}
	sess, err := o.createOrForkSession(ctx, spec)
	if err != nil && createdAutoWT != nil {
		o.rollbackAutoWorktree(autoRepoRoot, createdAutoWT)
	}
	return sess, err
}

// ForkSession natively forks an existing session into a new child session with a
// strictly distinct upstream thread/session identity.
func (o *Orchestrator) ForkSession(ctx context.Context, parentSessionID, worktreeID, title string) (protocol.Session, error) {
	return o.ForkSessionWithOptions(ctx, protocol.ForkSessionParams{
		SessionID:  parentSessionID,
		WorktreeID: worktreeID,
		Title:      title,
	})
}

// ForkSessionWithOptions forks an existing session into a child thread, supporting
// same-harness native forking, cross-harness portable context handoff forking,
// optional isolated worktree auto-creation, and child timeline seeding.
func (o *Orchestrator) ForkSessionWithOptions(ctx context.Context, params protocol.ForkSessionParams) (retSess protocol.Session, retErr error) {
	if params.CreateWorktree && strings.TrimSpace(params.WorktreeID) != "" {
		return protocol.Session{}, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			"worktree_id and create_worktree are mutually exclusive",
			nil,
		)
	}
	parent, err := o.store.GetSession(ctx, strings.TrimSpace(params.SessionID))
	if err != nil {
		return protocol.Session{}, err
	}

	targetHarness := params.TargetHarness
	if targetHarness == "" {
		targetHarness = parent.Harness
	}
	if !targetHarness.Valid() || targetHarness == protocol.HarnessPTY {
		return protocol.Session{}, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			fmt.Sprintf("unsupported structured session harness %q", targetHarness),
			map[string]any{"harness": string(targetHarness)},
		)
	}

	targetModel := strings.TrimSpace(params.TargetModel)
	if targetModel == "" && targetHarness == parent.Harness {
		targetModel = parent.Model
	}

	drv, ok := o.lookupDriver(targetHarness)
	if !ok {
		return protocol.Session{}, protocol.NewRPCError(
			protocol.CodeHarnessUnavailable,
			protocol.ErrHarnessUnavailable,
			fmt.Sprintf("no driver registered for harness %q", targetHarness),
			map[string]any{"harness": string(targetHarness)},
		)
	}

	release, err := o.beginExclusiveSessionOp(parent.ID, "fork")
	if err != nil {
		return protocol.Session{}, err
	}
	defer release()

	// Re-read parent after acquiring exclusive lock so LastSeq and metadata are current.
	parent, err = o.store.GetSession(ctx, parent.ID)
	if err != nil {
		return protocol.Session{}, err
	}
	parentLastSeq := parent.LastSeq

	proj, err := o.store.GetProject(ctx, parent.ProjectID)
	if err != nil {
		return protocol.Session{}, err
	}

	crossHarness := targetHarness != parent.Harness

	var (
		parentLive *liveSession
		isLive     bool
	)
	if !crossHarness {
		parentLive, isLive = o.getLiveSession(parent.ID)
		canFork := parent.Capabilities.CanFork
		if isLive && parentLive.handle != nil {
			canFork = canFork && parentLive.handle.Capabilities().CanFork
		}
		if !canFork {
			return protocol.Session{}, protocol.NewRPCError(
				protocol.CodeCapabilityUnsupported,
				protocol.ErrCapabilityUnsupported,
				"harness session does not support fork",
				map[string]any{"session_id": parent.ID, "harness": string(parent.Harness)},
			)
		}
	}

	var (
		targetWT      string
		targetWtPath  string
		targetWtInfo  *protocol.WorktreeInfo
		createdAutoWT *protocol.WorktreeInfo
	)
	defer func() {
		if retErr != nil && createdAutoWT != nil {
			o.rollbackAutoWorktree(proj.RootPath, createdAutoWT)
		}
	}()
	if params.CreateWorktree {
		wt, wtErr := o.createAutoWorktree(ctx, proj, params.WorktreeBranch, params.BaseBranch)
		if wtErr != nil {
			return protocol.Session{}, wtErr
		}
		createdAutoWT = &wt
		targetWtInfo = &wt
		targetWT = wt.ID
		targetWtPath = wt.Path
	} else {
		requestedWT := strings.TrimSpace(params.WorktreeID)
		if requestedWT == "" {
			requestedWT = parent.WorktreeID
		}
		targetWT, targetWtPath, targetWtInfo, err = o.resolveSessionWorktreeInfo(ctx, proj, requestedWT)
		if err != nil {
			return protocol.Session{}, err
		}
	}

	forkTitle := strings.TrimSpace(params.Title)
	if forkTitle == "" {
		forkTitle = parent.Title + " (fork)"
	}
	forkEffort := ""
	if targetHarness == parent.Harness {
		forkEffort = parent.ReasoningEffort
	}
	forkParams := protocol.CreateSessionParams{
		ProjectID:       parent.ProjectID,
		WorktreeID:      targetWT,
		Title:           forkTitle,
		Harness:         targetHarness,
		Model:           targetModel,
		ReasoningEffort: forkEffort,
		AccessMode:      parent.AccessMode,
	}

	// Cross-harness portable handoff fork path (does not require parent.Capabilities.CanFork).
	if crossHarness {
		packet, hErr := BuildContextHandoff(ctx, o.store, HandoffBuildOptions{
			SourceSessionID: parent.ID,
			SourceHarness:   parent.Harness,
			TargetHarness:   targetHarness,
			Mode:            HandoffModeFull,
			AfterSeq:        0,
		})
		if hErr != nil {
			return protocol.Session{}, hErr
		}
		return o.createOrForkSession(ctx, sessionLaunchSpec{
			params:             forkParams,
			proj:               &proj,
			wtResolved:         true,
			wtID:               targetWT,
			wtPath:             targetWtPath,
			wtInfo:             targetWtInfo,
			drv:                drv,
			parentSessionID:    parent.ID,
			cloneParentUpToSeq: parentLastSeq,
			isCrossHarnessFork: true,
			portableHandoff:    packet.PromptText,
		})
	}

	// Same-harness native fork path.
	var parentResume string
	if isLive && parentLive.handle != nil {
		if rtp, ok := parentLive.handle.(adapter.ResumeTokenProvider); ok {
			parentResume = strings.TrimSpace(rtp.ResumeToken())
		}
	}
	if parentResume == "" {
		parentResume = o.loadResumeTokenForHarness(ctx, parent.ProjectID, parent.ID, parent.Harness)
	}

	// Path 1 (Preferred): Driver implements atomic handshake-level SessionForkStarter.
	if forkStarter, ok := drv.(adapter.SessionForkStarter); ok {
		if parentResume == "" {
			return protocol.Session{}, protocol.NewRPCError(
				protocol.CodeConflict,
				protocol.ErrInvalidRequest,
				"parent session has no upstream resume token to fork",
				map[string]any{"session_id": parent.ID, "harness": string(parent.Harness)},
			)
		}
		return o.createOrForkSession(ctx, sessionLaunchSpec{
			params:             forkParams,
			proj:               &proj,
			wtResolved:         true,
			wtID:               targetWT,
			wtPath:             targetWtPath,
			wtInfo:             targetWtInfo,
			drv:                drv,
			parentSessionID:    parent.ID,
			parentResumeToken:  parentResume,
			forkStarter:        forkStarter,
			forkSourceToken:    parentResume,
			cloneParentUpToSeq: parentLastSeq,
		})
	}

	// Path 2 (Fallback): Live SessionHandle implements adapter.SessionForker.
	if !isLive && parent.Capabilities.CanResume && parentResume != "" {
		resumedLive, _, err := o.ensureLiveSession(ctx, parent.ID)
		if err != nil {
			return protocol.Session{}, err
		}
		parentLive = resumedLive
		isLive = true
		if parentLive.handle == nil || !parentLive.handle.Capabilities().CanFork {
			return protocol.Session{}, protocol.NewRPCError(
				protocol.CodeCapabilityUnsupported,
				protocol.ErrCapabilityUnsupported,
				"harness session does not support fork",
				map[string]any{"session_id": parent.ID, "harness": string(parent.Harness)},
			)
		}
		parentLive.mu.Lock()
		if parentLive.activeTurn != nil {
			busyTurn := parentLive.activeTurn.turnID
			parentLive.mu.Unlock()
			return protocol.Session{}, protocol.NewRPCError(
				protocol.CodeConflict,
				protocol.ErrSessionBusy,
				"cannot fork session while a turn is active",
				map[string]any{"session_id": parent.ID, "turn_id": busyTurn},
			)
		}
		parentLive.mu.Unlock()
		if rtp, ok := parentLive.handle.(adapter.ResumeTokenProvider); ok {
			if liveTok := strings.TrimSpace(rtp.ResumeToken()); liveTok != "" {
				parentResume = liveTok
			}
		}
	}

	if parentLive != nil && parentLive.handle != nil {
		if forker, ok := parentLive.handle.(adapter.SessionForker); ok {
			forkedToken, err := forker.ForkSession(ctx, targetWtPath)
			if err != nil {
				return protocol.Session{}, toRPCError(err)
			}
			forkedToken = strings.TrimSpace(forkedToken)
			if forkedToken == "" || (parentResume != "" && forkedToken == parentResume) {
				return protocol.Session{}, protocol.NewRPCError(
					protocol.CodeInternalError,
					protocol.ErrInternal,
					"harness fork did not produce a distinct upstream session token",
					map[string]any{"session_id": parent.ID, "harness": string(parent.Harness)},
				)
			}
			return o.createOrForkSession(ctx, sessionLaunchSpec{
				params:             forkParams,
				proj:               &proj,
				wtResolved:         true,
				wtID:               targetWT,
				wtPath:             targetWtPath,
				wtInfo:             targetWtInfo,
				drv:                drv,
				parentSessionID:    parent.ID,
				parentResumeToken:  parentResume,
				resumeToken:        forkedToken,
				cloneParentUpToSeq: parentLastSeq,
			})
		}
	}

	// Path 3 (Unsupported): Driver does not implement native session fork.
	return protocol.Session{}, protocol.NewRPCError(
		protocol.CodeCapabilityUnsupported,
		protocol.ErrCapabilityUnsupported,
		"harness driver does not implement native session fork",
		map[string]any{"session_id": parent.ID, "harness": string(parent.Harness)},
	)
}

func (o *Orchestrator) createOrForkSession(ctx context.Context, spec sessionLaunchSpec) (protocol.Session, error) {
	params := spec.params
	if strings.TrimSpace(params.ProjectID) == "" {
		return protocol.Session{}, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			"project_id is required",
			nil,
		)
	}
	if !params.Harness.Valid() || params.Harness == protocol.HarnessPTY {
		return protocol.Session{}, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			fmt.Sprintf("unsupported structured session harness %q", params.Harness),
			map[string]any{"harness": string(params.Harness)},
		)
	}

	var (
		proj   protocol.Project
		wtID   string
		wtPath string
		drv    adapter.Driver
		err    error
	)
	if spec.proj != nil {
		proj = *spec.proj
	} else {
		proj, err = o.store.GetProject(ctx, params.ProjectID)
		if err != nil {
			return protocol.Session{}, err
		}
	}

	var wtInfo *protocol.WorktreeInfo
	if spec.wtResolved {
		wtID = spec.wtID
		wtPath = spec.wtPath
		wtInfo = spec.wtInfo
		if wtInfo == nil && strings.TrimSpace(wtID) != "" {
			if gotWT, wtErr := o.store.GetWorktree(ctx, strings.TrimSpace(wtID)); wtErr == nil {
				wtInfo = &gotWT
			}
		}
	} else {
		wtID, wtPath, wtInfo, err = o.resolveSessionWorktreeInfo(ctx, proj, params.WorktreeID)
		if err != nil {
			return protocol.Session{}, err
		}
	}

	if spec.drv != nil {
		drv = spec.drv
	} else {
		var ok bool
		drv, ok = o.lookupDriver(params.Harness)
		if !ok {
			return protocol.Session{}, protocol.NewRPCError(
				protocol.CodeHarnessUnavailable,
				protocol.ErrHarnessUnavailable,
				fmt.Sprintf("no driver registered for harness %q", params.Harness),
				map[string]any{"harness": string(params.Harness)},
			)
		}
	}

	sessID, err := randomPrefixedID("sess_")
	if err != nil {
		return protocol.Session{}, err
	}
	accessMode := params.AccessMode
	if accessMode == "" {
		accessMode = protocol.AccessAsk
	}
	title := strings.TrimSpace(params.Title)
	if title == "" {
		title = "New Thread"
	}

	now := time.Now().UTC()
	branch := strings.TrimSpace(proj.DefaultBranch)
	headSHA := ""
	if wtInfo != nil {
		if b := strings.TrimSpace(wtInfo.Branch); b != "" {
			branch = b
		}
		headSHA = strings.TrimSpace(wtInfo.HeadCommit)
	}
	sourceCtx := &protocol.SessionSourceContext{
		RepoRoot:     proj.RootPath,
		WorktreePath: wtPath,
		Branch:       branch,
		HeadSHA:      headSHA,
		CapturedAt:   now,
	}

	sess := protocol.Session{
		ID:              sessID,
		ProjectID:       proj.ID,
		WorktreeID:      wtID,
		HostID:          o.hostID,
		ParentSessionID: spec.parentSessionID,
		Title:           title,
		Harness:         params.Harness,
		Model:           strings.TrimSpace(params.Model),
		ReasoningEffort: strings.TrimSpace(params.ReasoningEffort),
		AccessMode:      accessMode,
		Status:          protocol.SessionIdle,
		SourceContext:   sourceCtx,
		CreatedAt:       now,
		UpdatedAt:       now,
	}

	ls := &liveSession{
		sessionID:    sessID,
		projectID:    proj.ID,
		worktreeID:   wtID,
		worktreePath: wtPath,
		harness:      params.Harness,
		toolKinds:    make(map[string]string),
	}
	sink := &sessionEventSink{
		orch: o,
		ls:   ls,
	}

	// Persist initial session row first so any events emitted during StartSession /
	// StartForkedSession satisfy the foreign-key constraint on session_events(session_id).
	if err := o.store.CreateSession(ctx, sess); err != nil {
		return protocol.Session{}, err
	}

	cfg := adapter.SessionConfig{
		SessionID:       sessID,
		WorktreePath:    wtPath,
		Model:           sess.Model,
		ReasoningEffort: sess.ReasoningEffort,
		AccessMode:      sess.AccessMode,
		BinaryOverride:  o.binaryOverrides[strings.ToLower(string(params.Harness))],
		Sink:            sink,
		Approvals:       o.approvals,
	}

	var handle adapter.SessionHandle
	if spec.forkStarter != nil {
		cfg.ForkSourceToken = strings.TrimSpace(spec.forkSourceToken)
		cfg.ResumeToken = ""
		handle, err = spec.forkStarter.StartForkedSession(ctx, cfg)
	} else {
		cfg.ResumeToken = strings.TrimSpace(spec.resumeToken)
		cfg.ForkSourceToken = ""
		handle, err = drv.StartSession(ctx, cfg)
	}
	if err != nil {
		o.cleanupFailedSessionCreate(ls, sessID)
		return protocol.Session{}, toRPCError(err)
	}
	if handle == nil {
		o.cleanupFailedSessionCreate(ls, sessID)
		return protocol.Session{}, protocol.NewRPCError(
			protocol.CodeInternalError,
			protocol.ErrInternal,
			"harness driver returned nil session handle",
			map[string]any{"harness": string(params.Harness)},
		)
	}

	ls.handle = handle

	// Post-spawn distinct-token invariant for same-harness native forked sessions:
	// parent and child MUST never share the same upstream session/thread identity.
	if spec.parentSessionID != "" && !spec.isCrossHarnessFork && !spec.isGoalHandoff {
		var childToken string
		if rtp, ok := handle.(adapter.ResumeTokenProvider); ok {
			childToken = strings.TrimSpace(rtp.ResumeToken())
		}
		if childToken == "" || (spec.parentResumeToken != "" && childToken == spec.parentResumeToken) {
			o.cleanupFailedSessionCreate(ls, sessID)
			return protocol.Session{}, protocol.NewRPCError(
				protocol.CodeInternalError,
				protocol.ErrInternal,
				"forked session did not yield a distinct upstream resume token",
				map[string]any{"parent_session_id": spec.parentSessionID, "harness": string(params.Harness)},
			)
		}
	}

	sess.Capabilities = handle.Capabilities()
	if err := o.store.UpdateSession(ctx, sess); err != nil {
		o.cleanupFailedSessionCreate(ls, sessID)
		return protocol.Session{}, err
	}

	if err := o.persistResumeTokenFromHandle(ctx, proj.ID, sessID, handle); err != nil {
		o.cleanupFailedSessionCreate(ls, sessID)
		return protocol.Session{}, err
	}

	o.liveMu.Lock()
	o.live[sessID] = ls
	o.liveMu.Unlock()

	env, err := o.store.AppendEvent(ctx, sessID, "", protocol.EventSessionCreated, sess)
	if err != nil {
		o.cleanupFailedSessionCreate(ls, sessID)
		return protocol.Session{}, err
	}
	sess.LastSeq = env.Seq
	o.hub.Publish(env)

	if spec.parentSessionID != "" && !spec.isGoalHandoff {
		clonedEnvs, lastCopiedSeq, cloneErr := o.store.CloneSessionEvents(ctx, spec.parentSessionID, sessID, spec.cloneParentUpToSeq)
		if cloneErr == nil {
			for _, clonedEv := range clonedEnvs {
				o.hub.Publish(clonedEv)
			}
			if lastCopiedSeq > 0 {
				sess.LastSeq = lastCopiedSeq
			}
		}
		_ = o.saveSeqMemory(ctx, proj.ID, sessID, forkBaseSeqMemKey, sess.LastSeq)
		_ = o.saveSeqMemory(ctx, proj.ID, sessID, handoffCursorKeyForHarness(sess.Harness), sess.LastSeq)
		if strings.TrimSpace(spec.portableHandoff) != "" {
			_ = o.queuePendingHandoff(ctx, proj.ID, sessID, spec.portableHandoff)
		}
	}

	return sess, nil
}

func (o *Orchestrator) cleanupFailedSessionCreate(ls *liveSession, sessID string) {
	if o.approvals != nil {
		o.approvals.CancelSessionApprovals(sessID)
	}

	o.liveMu.Lock()
	if cur, ok := o.live[sessID]; ok && cur == ls {
		delete(o.live, sessID)
	}
	o.liveMu.Unlock()

	if ls != nil && ls.handle != nil {
		_ = ls.handle.Close()
	}

	cleanCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = o.store.DeleteSession(cleanCtx, sessID)
}

// StartTurn begins a new user prompt turn, transparently resuming the session subprocess
// with its stored ResumeToken if it is not currently running, injecting any queued portable
// context handoff preamble without truncating the user's prompt, and preserving clientMsgID
// verbatim inside the persisted EventTurnStarted JSON payload.
func (o *Orchestrator) StartTurn(ctx context.Context, params protocol.StartTurnParams, clientMsgID string) (string, error) {
	sessionID := strings.TrimSpace(params.SessionID)
	if sessionID == "" {
		return "", protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "session_id is required", nil)
	}
	if strings.TrimSpace(params.Prompt) == "" && len(params.Attachments) == 0 {
		return "", protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "prompt or attachments must not be empty", nil)
	}

	o.liveMu.RLock()
	if op := o.busyOps[sessionID]; op != "" {
		o.liveMu.RUnlock()
		return "", protocol.NewRPCError(
			protocol.CodeConflict,
			protocol.ErrSessionBusy,
			fmt.Sprintf("session is busy (%s in progress)", op),
			map[string]any{"session_id": sessionID, "operation": op},
		)
	}
	o.liveMu.RUnlock()

	ls, _, err := o.ensureLiveSession(ctx, sessionID)
	if err != nil {
		return "", err
	}
	return o.startTurnOnLive(ctx, ls, params, clientMsgID, nil)
}

func (o *Orchestrator) startTurnOnLive(
	ctx context.Context,
	ls *liveSession,
	params protocol.StartTurnParams,
	clientMsgID string,
	releaseDispatch func(),
) (string, error) {
	sessionID := ls.sessionID
	turnID, err := randomPrefixedID("turn_")
	if err != nil {
		if releaseDispatch != nil {
			ls.mu.Lock()
			releaseDispatch()
			ls.mu.Unlock()
		}
		return "", err
	}

	// Enforce strict lock hierarchy o.liveMu -> ls.mu to eliminate TOCTOU races against
	// concurrent exclusive lifecycle ops (fork, set_harness, move_worktree, merge_back).
	o.liveMu.Lock()
	if op := o.busyOps[sessionID]; op != "" {
		o.liveMu.Unlock()
		return "", protocol.NewRPCError(
			protocol.CodeConflict,
			protocol.ErrSessionBusy,
			fmt.Sprintf("session is busy (%s in progress)", op),
			map[string]any{"session_id": sessionID, "operation": op},
		)
	}
	if cur, ok := o.live[sessionID]; ok && cur != nil {
		ls = cur
	}
	ls.mu.Lock()
	if releaseDispatch != nil {
		releaseDispatch()
	}
	if ls.activeTurn != nil || (releaseDispatch == nil && ls.dispatchingCount > 0) {
		busyTurn := ""
		if ls.activeTurn != nil {
			busyTurn = ls.activeTurn.turnID
		}
		ls.mu.Unlock()
		o.liveMu.Unlock()
		return "", protocol.NewRPCError(
			protocol.CodeConflict,
			protocol.ErrSessionBusy,
			"session already has an active turn in progress",
			map[string]any{"session_id": sessionID, "turn_id": busyTurn},
		)
	}
	ts := &turnState{
		turnID:      turnID,
		prompt:      params.Prompt,
		attachments: params.Attachments,
		clientMsgID: strings.TrimSpace(clientMsgID),
	}
	ls.activeTurn = ts
	ls.mu.Unlock()
	o.liveMu.Unlock()

	pendingHandoff := o.loadPendingHandoff(ctx, ls.projectID, sessionID)
	promptForHarness := params.Prompt
	if pendingHandoff != "" {
		ls.mu.Lock()
		ts.hadPendingHandoff = true
		ls.mu.Unlock()
		if strings.TrimSpace(params.Prompt) != "" {
			promptForHarness = pendingHandoff + "\n\n" + params.Prompt
		} else {
			promptForHarness = pendingHandoff
		}
	}

	if err := ls.handle.StartTurn(ctx, adapter.TurnRequest{
		TurnID:      turnID,
		Prompt:      promptForHarness,
		Attachments: params.Attachments,
	}); err != nil {
		ls.mu.Lock()
		if ls.activeTurn != nil && ls.activeTurn.turnID == turnID {
			ls.activeTurn = nil
		}
		ls.mu.Unlock()
		return "", toRPCError(err)
	}

	if pendingHandoff != "" {
		_ = o.clearPendingHandoff(ctx, ls.projectID, sessionID)
	}

	if err := o.ensureTurnStartedLogged(ctx, ls, ts); err != nil {
		o.abortUnloggedTurn(ls, ts, turnID)
		return "", err
	}
	return turnID, nil
}

// QueueTurn enqueues a follow-up prompt into the session's FIFO queue when a turn is active,
// or dispatches it immediately when the session is idle.
func (o *Orchestrator) QueueTurn(ctx context.Context, params protocol.QueueTurnParams) (protocol.QueueTurnResult, error) {
	sessionID := strings.TrimSpace(params.SessionID)
	if sessionID == "" {
		return protocol.QueueTurnResult{}, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "session_id is required", nil)
	}
	if strings.TrimSpace(params.Prompt) == "" && len(params.Attachments) == 0 {
		return protocol.QueueTurnResult{}, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "prompt or attachments must not be empty", nil)
	}

	ls, _, err := o.ensureLiveSession(ctx, sessionID)
	if err != nil {
		return protocol.QueueTurnResult{}, err
	}

	queueID, err := randomPrefixedID("q_")
	if err != nil {
		return protocol.QueueTurnResult{}, err
	}

	enqueueLocked := func() (int, error) {
		item := queuedTurn{
			queueID:     queueID,
			prompt:      params.Prompt,
			attachments: slices.Clone(params.Attachments),
			createdAt:   time.Now().UTC(),
		}
		ls.queuedTurns = append(ls.queuedTurns, item)
		pos := len(ls.queuedTurns)
		ls.mu.Unlock()

		env, appErr := o.store.AppendEvent(ctx, sessionID, "", protocol.EventTurnQueued, protocol.TurnQueuedPayload{
			QueueID:     queueID,
			SessionID:   sessionID,
			Prompt:      item.prompt,
			Attachments: slices.Clone(item.attachments),
			Action:      "queued",
			Position:    pos,
		})
		if appErr != nil {
			ls.mu.Lock()
			if idx := slices.IndexFunc(ls.queuedTurns, func(q queuedTurn) bool { return q.queueID == queueID }); idx >= 0 {
				ls.queuedTurns = slices.Delete(ls.queuedTurns, idx, idx+1)
			}
			ls.mu.Unlock()
			return 0, appErr
		}
		o.hub.Publish(env)
		return pos, nil
	}

	ls.mu.Lock()
	if ls.activeTurn != nil || ls.dispatchingCount > 0 || len(ls.queuedTurns) > 0 {
		pos, qErr := enqueueLocked()
		if qErr != nil {
			return protocol.QueueTurnResult{}, qErr
		}
		return protocol.QueueTurnResult{
			QueueID:   queueID,
			SessionID: sessionID,
			Position:  pos,
		}, nil
	}
	ls.mu.Unlock()

	if _, startErr := o.startTurnOnLive(ctx, ls, protocol.StartTurnParams{
		SessionID:   sessionID,
		Prompt:      params.Prompt,
		Attachments: params.Attachments,
	}, "", nil); startErr != nil {
		var rpcErr *protocol.RPCError
		if errors.As(startErr, &rpcErr) && rpcErr.ErrorCode == protocol.ErrSessionBusy {
			ls.mu.Lock()
			pos, qErr := enqueueLocked()
			if qErr != nil {
				return protocol.QueueTurnResult{}, qErr
			}
			return protocol.QueueTurnResult{
				QueueID:   queueID,
				SessionID: sessionID,
				Position:  pos,
			}, nil
		}
		return protocol.QueueTurnResult{}, startErr
	}

	return protocol.QueueTurnResult{
		QueueID:   queueID,
		SessionID: sessionID,
		Position:  0,
	}, nil
}

// DequeueTurn removes a pending queued follow-up prompt before it is dispatched.
func (o *Orchestrator) DequeueTurn(ctx context.Context, sessionID, queueID string) error {
	sessionID = strings.TrimSpace(sessionID)
	queueID = strings.TrimSpace(queueID)
	if sessionID == "" || queueID == "" {
		return protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "session_id and queue_id are required", nil)
	}

	ls, ok := o.getLiveSession(sessionID)
	if !ok {
		if _, err := o.store.GetSession(ctx, sessionID); err != nil {
			return err
		}
		return protocol.NewRPCError(
			protocol.CodeNotFound,
			protocol.ErrInvalidParams,
			"queued turn not found",
			map[string]any{"session_id": sessionID, "queue_id": queueID},
		)
	}

	ls.mu.Lock()
	idx := slices.IndexFunc(ls.queuedTurns, func(q queuedTurn) bool {
		return q.queueID == queueID
	})
	if idx < 0 {
		ls.mu.Unlock()
		return protocol.NewRPCError(
			protocol.CodeNotFound,
			protocol.ErrInvalidParams,
			"queued turn not found",
			map[string]any{"session_id": sessionID, "queue_id": queueID},
		)
	}
	removed := ls.queuedTurns[idx]
	ls.queuedTurns = slices.Delete(ls.queuedTurns, idx, idx+1)
	ls.mu.Unlock()

	env, err := o.store.AppendEvent(ctx, sessionID, "", protocol.EventTurnQueued, protocol.TurnQueuedPayload{
		QueueID:     removed.queueID,
		SessionID:   sessionID,
		Prompt:      removed.prompt,
		Attachments: slices.Clone(removed.attachments),
		Action:      "dequeued",
		Position:    0,
	})
	if err != nil {
		return err
	}
	o.hub.Publish(env)
	return nil
}

// HandoffSession creates a fresh goal-directed child session linked to params.SessionID
// (supporting optional isolated worktree creation and target harness selection) and
// optionally starts its first turn with the user-reviewed SummaryPrompt.
func (o *Orchestrator) HandoffSession(ctx context.Context, params protocol.SessionHandoffParams) (retRes protocol.SessionHandoffResult, retErr error) {
	if params.CreateWorktree && strings.TrimSpace(params.WorktreeID) != "" {
		return protocol.SessionHandoffResult{}, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			"worktree_id and create_worktree are mutually exclusive",
			nil,
		)
	}
	parentID := strings.TrimSpace(params.SessionID)
	if parentID == "" {
		return protocol.SessionHandoffResult{}, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "session_id is required", nil)
	}
	parent, err := o.store.GetSession(ctx, parentID)
	if err != nil {
		return protocol.SessionHandoffResult{}, err
	}
	proj, err := o.store.GetProject(ctx, parent.ProjectID)
	if err != nil {
		return protocol.SessionHandoffResult{}, err
	}

	targetHarness := params.TargetHarness
	if targetHarness == "" {
		targetHarness = parent.Harness
	}
	if !targetHarness.Valid() || targetHarness == protocol.HarnessPTY {
		return protocol.SessionHandoffResult{}, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			fmt.Sprintf("unsupported structured session harness %q", targetHarness),
			map[string]any{"harness": string(targetHarness)},
		)
	}
	targetModel := strings.TrimSpace(params.TargetModel)
	if targetModel == "" && targetHarness == parent.Harness {
		targetModel = parent.Model
	}
	drv, ok := o.lookupDriver(targetHarness)
	if !ok {
		return protocol.SessionHandoffResult{}, protocol.NewRPCError(
			protocol.CodeHarnessUnavailable,
			protocol.ErrHarnessUnavailable,
			fmt.Sprintf("no driver registered for harness %q", targetHarness),
			map[string]any{"harness": string(targetHarness)},
		)
	}

	var (
		targetWT      string
		targetWtPath  string
		targetWtInfo  *protocol.WorktreeInfo
		createdAutoWT *protocol.WorktreeInfo
	)
	defer func() {
		if retErr != nil && createdAutoWT != nil {
			o.rollbackAutoWorktree(proj.RootPath, createdAutoWT)
		}
	}()
	if params.CreateWorktree {
		wt, wtErr := o.createAutoWorktree(ctx, proj, params.WorktreeBranch, params.BaseBranch)
		if wtErr != nil {
			return protocol.SessionHandoffResult{}, wtErr
		}
		createdAutoWT = &wt
		targetWtInfo = &wt
		targetWT = wt.ID
		targetWtPath = wt.Path
	} else {
		requestedWT := strings.TrimSpace(params.WorktreeID)
		if requestedWT == "" {
			requestedWT = parent.WorktreeID
		}
		targetWT, targetWtPath, targetWtInfo, err = o.resolveSessionWorktreeInfo(ctx, proj, requestedWT)
		if err != nil {
			return protocol.SessionHandoffResult{}, err
		}
	}

	title := strings.TrimSpace(params.Title)
	if title == "" {
		title = deriveHandoffTitle(params.Goal, parent.Title)
	}

	handoffEffort := ""
	if targetHarness == parent.Harness {
		handoffEffort = parent.ReasoningEffort
	}

	child, err := o.createOrForkSession(ctx, sessionLaunchSpec{
		params: protocol.CreateSessionParams{
			ProjectID:       parent.ProjectID,
			WorktreeID:      targetWT,
			Title:           title,
			Harness:         targetHarness,
			Model:           targetModel,
			ReasoningEffort: handoffEffort,
			AccessMode:      parent.AccessMode,
		},
		proj:            &proj,
		wtResolved:      true,
		wtID:            targetWT,
		wtPath:          targetWtPath,
		wtInfo:          targetWtInfo,
		drv:             drv,
		parentSessionID: parent.ID,
		isGoalHandoff:   true,
	})
	if err != nil {
		return protocol.SessionHandoffResult{}, err
	}

	var turnID string
	if strings.TrimSpace(params.SummaryPrompt) != "" {
		turnID, err = o.StartTurn(ctx, protocol.StartTurnParams{
			SessionID: child.ID,
			Prompt:    params.SummaryPrompt,
		}, "")
		if err != nil {
			return protocol.SessionHandoffResult{}, err
		}
		if refreshed, getErr := o.store.GetSession(ctx, child.ID); getErr == nil {
			child = refreshed
		}
	}

	return protocol.SessionHandoffResult{
		Session: child,
		TurnID:  turnID,
	}, nil
}

// UpdatePlan validates and persists human-edited plan steps as EventPlanUpdated, broadcasts
// the update over EventHub, and optionally notifies the agent via SteerTurn, StartTurn, or QueueTurn.
func (o *Orchestrator) UpdatePlan(ctx context.Context, params protocol.UpdatePlanParams) (protocol.PlanUpdatedPayload, error) {
	sessionID := strings.TrimSpace(params.SessionID)
	if sessionID == "" {
		return protocol.PlanUpdatedPayload{}, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "session_id is required", nil)
	}
	sess, err := o.store.GetSession(ctx, sessionID)
	if err != nil {
		return protocol.PlanUpdatedPayload{}, err
	}

	steps := make([]protocol.PlanStep, len(params.Steps))
	for i, st := range params.Steps {
		title := strings.TrimSpace(st.Title)
		if title == "" {
			return protocol.PlanUpdatedPayload{}, protocol.NewRPCError(
				protocol.CodeInvalidParams,
				protocol.ErrInvalidParams,
				fmt.Sprintf("plan step %d title must not be empty", i+1),
				map[string]any{"index": i},
			)
		}
		status := strings.TrimSpace(st.Status)
		if status == "" {
			status = "pending"
		}
		switch status {
		case "pending", "in_progress", "done", "skipped", "failed":
		default:
			return protocol.PlanUpdatedPayload{}, protocol.NewRPCError(
				protocol.CodeInvalidParams,
				protocol.ErrInvalidParams,
				fmt.Sprintf("invalid plan step status %q", status),
				map[string]any{"index": i, "status": status},
			)
		}
		id := strings.TrimSpace(st.ID)
		if id == "" {
			id = fmt.Sprintf("step_%d", i+1)
		}
		steps[i] = protocol.PlanStep{
			ID:     id,
			Title:  title,
			Status: status,
		}
	}

	payload := protocol.PlanUpdatedPayload{Steps: steps}
	env, err := o.store.AppendEvent(ctx, sessionID, "", protocol.EventPlanUpdated, payload)
	if err != nil {
		return protocol.PlanUpdatedPayload{}, err
	}
	o.hub.Publish(env)

	if params.SendToAgent {
		prompt := formatPlanRevisionPrompt(steps, params.Note)
		running := false
		var activeTurnID string
		if ls, ok := o.getLiveSession(sessionID); ok {
			ls.mu.Lock()
			if ls.activeTurn != nil {
				running = true
				activeTurnID = ls.activeTurn.turnID
			}
			ls.mu.Unlock()
		}

		if running && sess.Capabilities.CanSteer {
			if _, steerErr := o.SteerTurn(ctx, protocol.SteerTurnParams{
				SessionID:   sessionID,
				TurnID:      activeTurnID,
				Instruction: prompt,
			}, ""); steerErr == nil {
				return payload, nil
			}
		}
		if running {
			if _, qErr := o.QueueTurn(ctx, protocol.QueueTurnParams{
				SessionID: sessionID,
				Prompt:    prompt,
			}); qErr != nil {
				return payload, qErr
			}
			return payload, nil
		}
		if _, startErr := o.StartTurn(ctx, protocol.StartTurnParams{
			SessionID: sessionID,
			Prompt:    prompt,
		}, ""); startErr != nil {
			var rpcErr *protocol.RPCError
			if errors.As(startErr, &rpcErr) && rpcErr.ErrorCode == protocol.ErrSessionBusy {
				if _, qErr := o.QueueTurn(ctx, protocol.QueueTurnParams{
					SessionID: sessionID,
					Prompt:    prompt,
				}); qErr != nil {
					return payload, qErr
				}
				return payload, nil
			}
			return payload, startErr
		}
	}

	return payload, nil
}

// SteerTurn injects mid-turn instructions or diff review annotations into an active turn,
// preserving clientMsgID verbatim in the persisted EventTurnSteered JSON payload.
func (o *Orchestrator) SteerTurn(ctx context.Context, params protocol.SteerTurnParams, clientMsgID string) (string, error) {
	sessionID := strings.TrimSpace(params.SessionID)
	if sessionID == "" {
		return "", protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "session_id is required", nil)
	}
	if strings.TrimSpace(params.Instruction) == "" && len(params.Annotations) == 0 {
		return "", protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "instruction or annotations must not be empty", nil)
	}

	sess, err := o.store.GetSession(ctx, sessionID)
	if err != nil {
		return "", err
	}
	if !sess.Capabilities.CanSteer {
		return "", protocol.NewRPCError(
			protocol.CodeCapabilityUnsupported,
			protocol.ErrCapabilityUnsupported,
			"session harness does not support mid-turn steering",
			map[string]any{"session_id": sessionID, "harness": string(sess.Harness)},
		)
	}

	ls, ok := o.getLiveSession(sessionID)
	if !ok {
		return "", protocol.NewRPCError(
			protocol.CodeConflict,
			protocol.ErrInvalidParams,
			"session has no active turn to steer",
			map[string]any{"session_id": sessionID},
		)
	}

	ls.mu.Lock()
	if ls.activeTurn == nil {
		ls.mu.Unlock()
		return "", protocol.NewRPCError(
			protocol.CodeConflict,
			protocol.ErrInvalidParams,
			"session has no active turn to steer",
			map[string]any{"session_id": sessionID},
		)
	}
	active := ls.activeTurn
	turnID := strings.TrimSpace(params.TurnID)
	if turnID == "" {
		turnID = active.turnID
	}
	st := &steerState{
		turnID:      turnID,
		instruction: params.Instruction,
		annotations: params.Annotations,
		clientMsgID: strings.TrimSpace(clientMsgID),
	}
	ls.pendingSteer = st
	ls.mu.Unlock()

	if err := ls.handle.SteerTurn(ctx, adapter.SteerRequest{
		TurnID:      turnID,
		Instruction: params.Instruction,
		Annotations: params.Annotations,
	}); err != nil {
		ls.mu.Lock()
		if ls.pendingSteer == st {
			ls.pendingSteer = nil
		}
		ls.mu.Unlock()
		return "", toRPCError(err)
	}

	if err := o.ensureTurnSteeredLogged(ctx, ls, st); err != nil {
		ls.mu.Lock()
		if ls.pendingSteer == st {
			ls.pendingSteer = nil
		}
		ls.mu.Unlock()
		o.abortUnloggedTurn(ls, active, turnID)
		return "", err
	}
	return turnID, nil
}

func (o *Orchestrator) abortUnloggedTurn(ls *liveSession, ts *turnState, fallbackTurnID string) {
	if ls == nil {
		return
	}
	turnID := strings.TrimSpace(fallbackTurnID)
	if turnID == "" && ts != nil {
		turnID = ts.turnID
	}

	if o.approvals != nil {
		o.approvals.CancelSessionApprovals(ls.sessionID)
	}

	ls.mu.Lock()
	unstarted := ts != nil && !ts.turnStartedEmitted
	if ls.activeTurn != nil && ((ts != nil && ls.activeTurn == ts) || (turnID != "" && ls.activeTurn.turnID == turnID)) {
		if !ls.activeTurn.turnStartedEmitted {
			unstarted = true
		}
	}
	if unstarted && turnID != "" {
		if ls.abortedTurns == nil {
			ls.abortedTurns = make(map[string]struct{})
		}
		ls.abortedTurns[turnID] = struct{}{}
	}
	ls.mu.Unlock()

	if ls.handle != nil {
		cancelCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		cancelErr := ls.handle.CancelTurn(cancelCtx, turnID)
		cancel()
		if cancelErr != nil {
			o.liveMu.Lock()
			if cur, ok := o.live[ls.sessionID]; ok && cur == ls {
				delete(o.live, ls.sessionID)
			}
			o.liveMu.Unlock()
			_ = ls.handle.Close()
		}
	}

	ls.mu.Lock()
	if ls.activeTurn != nil && ((ts != nil && ls.activeTurn == ts) || (turnID != "" && ls.activeTurn.turnID == turnID)) {
		ls.activeTurn = nil
	}
	if ls.pendingSteer != nil && (turnID == "" || ls.pendingSteer.turnID == turnID) {
		ls.pendingSteer = nil
	}
	ls.mu.Unlock()
}

// CancelTurn cancels the active turn of sessionID (and expires any pending approvals).
func (o *Orchestrator) CancelTurn(ctx context.Context, sessionID, turnID string) error {
	sessionID = strings.TrimSpace(sessionID)
	sess, err := o.store.GetSession(ctx, sessionID)
	if err != nil {
		return err
	}
	if !sess.Capabilities.SupportsCancel {
		return protocol.NewRPCError(
			protocol.CodeCapabilityUnsupported,
			protocol.ErrCapabilityUnsupported,
			"session harness does not support turn cancellation",
			map[string]any{"session_id": sessionID},
		)
	}

	o.approvals.CancelSessionApprovals(sessionID)

	ls, ok := o.getLiveSession(sessionID)
	if !ok {
		return nil
	}
	ls.mu.Lock()
	if turnID == "" && ls.activeTurn != nil {
		turnID = ls.activeTurn.turnID
	}
	ls.mu.Unlock()

	if err := ls.handle.CancelTurn(ctx, turnID); err != nil {
		return toRPCError(err)
	}
	return nil
}

// SubmitAnnotations delivers inline Diff review annotations to sessionID: steering the
// active turn if running & CanSteer, or starting a new turn otherwise.
func (o *Orchestrator) SubmitAnnotations(
	ctx context.Context,
	params protocol.SubmitAnnotationsParams,
	clientMsgID string,
) (turnID string, mode string, err error) {
	sessionID := strings.TrimSpace(params.SessionID)
	if sessionID == "" || len(params.Annotations) == 0 {
		return "", "", protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			"session_id and non-empty annotations are required",
			nil,
		)
	}

	sess, err := o.store.GetSession(ctx, sessionID)
	if err != nil {
		return "", "", err
	}

	formatted := formatAnnotationsPrompt(params.Prompt, params.Annotations)

	if ls, ok := o.getLiveSession(sessionID); ok && sess.Capabilities.CanSteer {
		ls.mu.Lock()
		running := ls.activeTurn != nil
		var activeTurnID string
		if running {
			activeTurnID = ls.activeTurn.turnID
		}
		ls.mu.Unlock()

		if running {
			tID, steerErr := o.SteerTurn(ctx, protocol.SteerTurnParams{
				SessionID:   sessionID,
				TurnID:      activeTurnID,
				Instruction: formatted,
				Annotations: params.Annotations,
			}, clientMsgID)
			if steerErr == nil {
				return tID, "steered", nil
			}
		}
	}

	attachments := make([]protocol.ContextAttachment, 0, len(params.Annotations))
	for _, ann := range params.Annotations {
		attachments = append(attachments, protocol.ContextAttachment{
			Kind:      "diff_annotation",
			Path:      ann.FilePath,
			StartLine: ann.Line,
			EndLine:   ann.Line,
			Content:   ann.Comment,
		})
	}
	tID, startErr := o.StartTurn(ctx, protocol.StartTurnParams{
		SessionID:   sessionID,
		Prompt:      formatted,
		Attachments: attachments,
	}, clientMsgID)
	if startErr != nil {
		return "", "", startErr
	}
	return tID, "started", nil
}

// SetModel switches the model on a session and emits EventSessionUpdated.
func (o *Orchestrator) SetModel(ctx context.Context, sessionID, modelID string) (protocol.Session, error) {
	if strings.TrimSpace(modelID) == "" {
		return protocol.Session{}, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "session_id and model are required", nil)
	}
	return o.SetModelWithEffort(ctx, sessionID, modelID, "")
}

// SetModelWithEffort switches the model and/or reasoning effort on a session and emits EventSessionUpdated.
// Either modelID or effort may be omitted to update only the other field.
func (o *Orchestrator) SetModelWithEffort(ctx context.Context, sessionID, modelID, effort string) (protocol.Session, error) {
	sessionID = strings.TrimSpace(sessionID)
	modelID = strings.TrimSpace(modelID)
	effort = strings.TrimSpace(effort)
	if sessionID == "" || (modelID == "" && effort == "") {
		return protocol.Session{}, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "session_id and model or reasoning_effort are required", nil)
	}
	sess, err := o.store.GetSession(ctx, sessionID)
	if err != nil {
		return protocol.Session{}, err
	}

	ls, isLive := o.getLiveSession(sessionID)

	if modelID != "" && (modelID != sess.Model || effort == "") {
		if !sess.Capabilities.SupportsModelSwitch {
			return protocol.Session{}, protocol.NewRPCError(
				protocol.CodeCapabilityUnsupported,
				protocol.ErrCapabilityUnsupported,
				"session harness does not support dynamic model switching",
				map[string]any{"session_id": sessionID, "harness": string(sess.Harness)},
			)
		}
		if isLive {
			if err := ls.handle.SetModel(ctx, modelID); err != nil {
				return protocol.Session{}, toRPCError(err)
			}
			sess.Capabilities = ls.handle.Capabilities()
		}
		sess.Model = modelID
	}

	if effort != "" {
		if isLive {
			if setter, ok := ls.handle.(adapter.ReasoningEffortSetter); ok {
				if err := setter.SetReasoningEffort(ctx, effort); err != nil {
					return protocol.Session{}, toRPCError(err)
				}
			}
		}
		sess.ReasoningEffort = effort
	}

	sess.UpdatedAt = time.Now().UTC()
	if err := o.store.UpdateSession(ctx, sess); err != nil {
		return protocol.Session{}, err
	}
	if env, err := o.store.AppendEvent(ctx, sess.ID, "", protocol.EventSessionUpdated, sess); err == nil {
		sess.LastSeq = env.Seq
		o.hub.Publish(env)
	}
	return sess, nil
}

// SetAccessMode updates the tool autonomy mode on a session and emits EventSessionUpdated.
func (o *Orchestrator) SetAccessMode(ctx context.Context, sessionID string, mode protocol.AccessMode) (protocol.Session, error) {
	sessionID = strings.TrimSpace(sessionID)
	switch mode {
	case protocol.AccessAsk, protocol.AccessAutoEdit, protocol.AccessFullAuto, protocol.AccessPlan:
	default:
		return protocol.Session{}, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			fmt.Sprintf("invalid access_mode %q", mode),
			map[string]any{"access_mode": string(mode)},
		)
	}
	sess, err := o.store.GetSession(ctx, sessionID)
	if err != nil {
		return protocol.Session{}, err
	}
	if ls, ok := o.getLiveSession(sessionID); ok {
		if err := ls.handle.SetAccessMode(ctx, mode); err != nil {
			return protocol.Session{}, toRPCError(err)
		}
		sess.Capabilities = ls.handle.Capabilities()
	}
	sess.AccessMode = mode
	sess.UpdatedAt = time.Now().UTC()
	if err := o.store.UpdateSession(ctx, sess); err != nil {
		return protocol.Session{}, err
	}
	if env, err := o.store.AppendEvent(ctx, sess.ID, "", protocol.EventSessionUpdated, sess); err == nil {
		sess.LastSeq = env.Seq
		o.hub.Publish(env)
	}
	return sess, nil
}

// RenameSession updates a session's title and emits EventSessionUpdated.
func (o *Orchestrator) RenameSession(ctx context.Context, sessionID, title string) (protocol.Session, error) {
	sessionID = strings.TrimSpace(sessionID)
	title = strings.TrimSpace(title)
	if sessionID == "" || title == "" {
		return protocol.Session{}, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "session_id and title are required", nil)
	}
	sess, err := o.store.GetSession(ctx, sessionID)
	if err != nil {
		return protocol.Session{}, err
	}
	sess.Title = title
	sess.UpdatedAt = time.Now().UTC()
	if err := o.store.UpdateSession(ctx, sess); err != nil {
		return protocol.Session{}, err
	}
	if env, err := o.store.AppendEvent(ctx, sess.ID, "", protocol.EventSessionUpdated, sess); err == nil {
		sess.LastSeq = env.Seq
		o.hub.Publish(env)
	}
	return sess, nil
}

// SetHarness switches an idle session's active harness in-place with a token-budgeted
// portable context handoff (using delta handoff + native resume token restoration when
// returning to a previously used harness on the same thread).
func (o *Orchestrator) SetHarness(ctx context.Context, params protocol.SetSessionHarnessParams) (protocol.Session, error) {
	sessionID := strings.TrimSpace(params.SessionID)
	if sessionID == "" {
		return protocol.Session{}, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "session_id is required", nil)
	}
	if !params.Harness.Valid() || params.Harness == protocol.HarnessPTY {
		return protocol.Session{}, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			fmt.Sprintf("unsupported structured session harness %q", params.Harness),
			map[string]any{"harness": string(params.Harness)},
		)
	}

	sess, err := o.store.GetSession(ctx, sessionID)
	if err != nil {
		return protocol.Session{}, err
	}

	drv, ok := o.lookupDriver(params.Harness)
	if !ok {
		return protocol.Session{}, protocol.NewRPCError(
			protocol.CodeHarnessUnavailable,
			protocol.ErrHarnessUnavailable,
			fmt.Sprintf("no driver registered for harness %q", params.Harness),
			map[string]any{"harness": string(params.Harness)},
		)
	}

	targetModel := strings.TrimSpace(params.Model)
	targetEffort := strings.TrimSpace(params.ReasoningEffort)
	if sess.Harness == params.Harness {
		if (targetModel != "" && targetModel != sess.Model) || (targetEffort != "" && targetEffort != sess.ReasoningEffort) {
			return o.SetModelWithEffort(ctx, sess.ID, targetModel, targetEffort)
		}
		return sess, nil
	}

	release, err := o.beginExclusiveSessionOp(sess.ID, "set_harness")
	if err != nil {
		return protocol.Session{}, err
	}
	defer release()

	// Re-read after acquiring exclusive lock.
	sess, err = o.store.GetSession(ctx, sessionID)
	if err != nil {
		return protocol.Session{}, err
	}
	if sess.Harness == params.Harness {
		if (targetModel != "" && targetModel != sess.Model) || (targetEffort != "" && targetEffort != sess.ReasoningEffort) {
			return o.SetModelWithEffort(ctx, sess.ID, targetModel, targetEffort)
		}
		return sess, nil
	}

	oldHarness := sess.Harness
	var oldToken string
	if oldLive, isLive := o.getLiveSession(sess.ID); isLive && oldLive.handle != nil {
		if rtp, ok := oldLive.handle.(adapter.ResumeTokenProvider); ok {
			oldToken = strings.TrimSpace(rtp.ResumeToken())
		}
	}
	if oldToken == "" {
		oldToken = o.loadResumeTokenForHarness(ctx, sess.ProjectID, sess.ID, oldHarness)
	}
	if oldToken != "" {
		_ = o.saveHarnessResumeTokenOnly(ctx, sess.ProjectID, sess.ID, oldHarness, oldToken)
	}
	oldLastSeq := sess.LastSeq

	targetResumeToken := o.loadResumeTokenForHarness(ctx, sess.ProjectID, sess.ID, params.Harness)
	mode := HandoffModeFull
	var afterSeq uint64
	if targetResumeToken != "" {
		mode = HandoffModeDelta
		afterSeq = o.loadSeqMemory(ctx, sess.ProjectID, sess.ID, handoffCursorKeyForHarness(params.Harness))
	}

	packet, err := BuildContextHandoff(ctx, o.store, HandoffBuildOptions{
		SourceSessionID: sess.ID,
		SourceHarness:   oldHarness,
		TargetHarness:   params.Harness,
		Mode:            mode,
		AfterSeq:        afterSeq,
	})
	if err != nil {
		return protocol.Session{}, err
	}

	proj, err := o.store.GetProject(ctx, sess.ProjectID)
	if err != nil {
		return protocol.Session{}, err
	}
	wtID, wtPath, err := o.resolveSessionWorktree(ctx, proj, sess.WorktreeID)
	if err != nil {
		return protocol.Session{}, err
	}

	// Close old live handle cleanly before spawning target harness.
	_ = o.CloseSession(sess.ID)

	ls := &liveSession{
		sessionID:    sess.ID,
		projectID:    sess.ProjectID,
		worktreeID:   wtID,
		worktreePath: wtPath,
		harness:      params.Harness,
		toolKinds:    make(map[string]string),
	}
	sink := &sessionEventSink{
		orch: o,
		ls:   ls,
	}

	effectiveEffort := targetEffort
	if effectiveEffort == "" {
		effectiveEffort = sess.ReasoningEffort
	}

	newHandle, err := drv.StartSession(ctx, adapter.SessionConfig{
		SessionID:       sess.ID,
		ResumeToken:     targetResumeToken,
		WorktreePath:    wtPath,
		Model:           targetModel,
		ReasoningEffort: effectiveEffort,
		AccessMode:      sess.AccessMode,
		BinaryOverride:  o.binaryOverrides[strings.ToLower(string(params.Harness))],
		Sink:            sink,
		Approvals:       o.approvals,
	})
	if err != nil {
		// Do NOT overwrite stored sess.Harness so the old harness stays intact and lazily resumable.
		return protocol.Session{}, toRPCError(err)
	}
	if newHandle == nil {
		return protocol.Session{}, protocol.NewRPCError(
			protocol.CodeInternalError,
			protocol.ErrInternal,
			"harness driver returned nil session handle",
			map[string]any{"harness": string(params.Harness)},
		)
	}

	ls.handle = newHandle
	sess.Harness = params.Harness
	sess.Model = targetModel
	sess.ReasoningEffort = effectiveEffort
	sess.Capabilities = newHandle.Capabilities()
	sess.UpdatedAt = time.Now().UTC()

	if err := o.store.UpdateSession(ctx, sess); err != nil {
		_ = newHandle.Close()
		return protocol.Session{}, err
	}

	var newToken string
	if rtp, ok := newHandle.(adapter.ResumeTokenProvider); ok {
		newToken = strings.TrimSpace(rtp.ResumeToken())
	}
	if newToken == "" {
		newToken = targetResumeToken
	}
	if newToken != "" {
		_ = o.persistResumeTokenForHarness(ctx, sess.ProjectID, sess.ID, params.Harness, newToken)
	}

	o.liveMu.Lock()
	o.live[sess.ID] = ls
	o.liveMu.Unlock()

	oldCursorSeq := oldLastSeq
	if packet.PromptText != "" {
		_ = o.queuePendingHandoff(ctx, sess.ProjectID, sess.ID, packet.PromptText)
		entryID, _ := randomPrefixedID("handoff_")
		wl := protocol.WorkLogPayload{
			EntryID:   entryID,
			Kind:      "handoff",
			Title:     fmt.Sprintf("Switched harness: %s -> %s", oldHarness, params.Harness),
			Summary:   fmt.Sprintf("mode=%s items=%d omitted=%d tokens=%d", packet.Mode, packet.IncludedItems, packet.OmittedItems, packet.EstimatedTokens),
			FilePaths: packet.ChangedFiles,
			Status:    "done",
		}
		if wlEnv, wlErr := o.store.AppendEvent(ctx, sess.ID, "", protocol.EventWorkLogEntry, wl); wlErr == nil {
			sess.LastSeq = wlEnv.Seq
			oldCursorSeq = wlEnv.Seq
			o.hub.Publish(wlEnv)
		}
	} else {
		_ = o.clearPendingHandoff(ctx, sess.ProjectID, sess.ID)
	}
	_ = o.saveSeqMemory(ctx, sess.ProjectID, sess.ID, handoffCursorKeyForHarness(oldHarness), oldCursorSeq)

	if env, evErr := o.store.AppendEvent(ctx, sess.ID, "", protocol.EventSessionUpdated, sess); evErr == nil {
		sess.LastSeq = env.Seq
		o.hub.Publish(env)
	}
	_ = o.saveSeqMemory(ctx, sess.ProjectID, sess.ID, handoffCursorKeyForHarness(params.Harness), sess.LastSeq)

	return sess, nil
}

// MoveWorktree migrates an idle session from its current checkout or worktree to an
// existing or newly created Git worktree, attempting native ResumeToken migration first
// and falling back to a fresh session + portable context handoff if upstream refuses.
func (o *Orchestrator) MoveWorktree(ctx context.Context, params protocol.MoveSessionWorktreeParams) (retSess protocol.Session, retErr error) {
	sessionID := strings.TrimSpace(params.SessionID)
	if sessionID == "" {
		return protocol.Session{}, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "session_id is required", nil)
	}
	if strings.TrimSpace(params.WorktreeID) == "" && !params.CreateWorktree {
		return protocol.Session{}, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "worktree_id or create_worktree is required", nil)
	}
	if strings.TrimSpace(params.WorktreeID) != "" && params.CreateWorktree {
		return protocol.Session{}, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "worktree_id and create_worktree are mutually exclusive", nil)
	}

	sess, err := o.store.GetSession(ctx, sessionID)
	if err != nil {
		return protocol.Session{}, err
	}

	release, err := o.beginExclusiveSessionOp(sess.ID, "move_worktree")
	if err != nil {
		return protocol.Session{}, err
	}
	defer release()

	sess, err = o.store.GetSession(ctx, sessionID)
	if err != nil {
		return protocol.Session{}, err
	}

	proj, err := o.store.GetProject(ctx, sess.ProjectID)
	if err != nil {
		return protocol.Session{}, err
	}

	var (
		targetWT      string
		targetWtPath  string
		createdAutoWT *protocol.WorktreeInfo
	)
	defer func() {
		if retErr != nil && createdAutoWT != nil {
			o.rollbackAutoWorktree(proj.RootPath, createdAutoWT)
		}
	}()
	if params.CreateWorktree {
		wt, wtErr := o.createAutoWorktree(ctx, proj, params.Branch, params.BaseBranch)
		if wtErr != nil {
			return protocol.Session{}, wtErr
		}
		createdAutoWT = &wt
		targetWT = wt.ID
		targetWtPath = wt.Path
	} else {
		wt, wtErr := o.store.GetWorktree(ctx, strings.TrimSpace(params.WorktreeID))
		if wtErr != nil {
			return protocol.Session{}, wtErr
		}
		if wt.ProjectID != sess.ProjectID {
			return protocol.Session{}, protocol.NewRPCError(
				protocol.CodeInvalidParams,
				protocol.ErrInvalidParams,
				"target worktree belongs to a different project",
				map[string]any{"worktree_id": wt.ID, "project_id": sess.ProjectID},
			)
		}
		targetWT = wt.ID
		targetWtPath = wt.Path
	}

	if targetWT == sess.WorktreeID {
		return sess, nil
	}

	drv, ok := o.lookupDriver(sess.Harness)
	if !ok {
		return protocol.Session{}, protocol.NewRPCError(
			protocol.CodeHarnessUnavailable,
			protocol.ErrHarnessUnavailable,
			fmt.Sprintf("no driver registered for harness %q", sess.Harness),
			map[string]any{"harness": string(sess.Harness)},
		)
	}

	var curToken string
	if curLive, isLive := o.getLiveSession(sess.ID); isLive && curLive.handle != nil {
		if rtp, ok := curLive.handle.(adapter.ResumeTokenProvider); ok {
			curToken = strings.TrimSpace(rtp.ResumeToken())
		}
	}
	if curToken == "" {
		curToken = o.loadResumeTokenForHarness(ctx, sess.ProjectID, sess.ID, sess.Harness)
	}
	if curToken != "" {
		_ = o.persistResumeTokenForHarness(ctx, sess.ProjectID, sess.ID, sess.Harness, curToken)
	}
	_ = o.saveSeqMemory(ctx, sess.ProjectID, sess.ID, handoffCursorKeyForHarness(sess.Harness), sess.LastSeq)

	fallbackPacket, _ := BuildContextHandoff(ctx, o.store, HandoffBuildOptions{
		SourceSessionID: sess.ID,
		SourceHarness:   sess.Harness,
		TargetHarness:   sess.Harness,
		Mode:            HandoffModeFull,
		AfterSeq:        0,
	})

	_ = o.CloseSession(sess.ID)

	ls := &liveSession{
		sessionID:    sess.ID,
		projectID:    sess.ProjectID,
		worktreeID:   targetWT,
		worktreePath: targetWtPath,
		harness:      sess.Harness,
		toolKinds:    make(map[string]string),
	}
	sink := &sessionEventSink{
		orch: o,
		ls:   ls,
	}

	var (
		newHandle         adapter.SessionHandle
		startErr          error
		usedFallbackFresh bool
	)
	if sess.Capabilities.CanResume && curToken != "" {
		newHandle, startErr = drv.StartSession(ctx, adapter.SessionConfig{
			SessionID:       sess.ID,
			ResumeToken:     curToken,
			WorktreePath:    targetWtPath,
			Model:           sess.Model,
			ReasoningEffort: sess.ReasoningEffort,
			AccessMode:      sess.AccessMode,
			BinaryOverride:  o.binaryOverrides[strings.ToLower(string(sess.Harness))],
			Sink:            sink,
			Approvals:       o.approvals,
		})
	}
	if newHandle == nil {
		usedFallbackFresh = true
		newHandle, startErr = drv.StartSession(ctx, adapter.SessionConfig{
			SessionID:       sess.ID,
			ResumeToken:     "",
			WorktreePath:    targetWtPath,
			Model:           sess.Model,
			ReasoningEffort: sess.ReasoningEffort,
			AccessMode:      sess.AccessMode,
			BinaryOverride:  o.binaryOverrides[strings.ToLower(string(sess.Harness))],
			Sink:            sink,
			Approvals:       o.approvals,
		})
	}
	if startErr != nil {
		return protocol.Session{}, toRPCError(startErr)
	}
	if newHandle == nil {
		return protocol.Session{}, protocol.NewRPCError(
			protocol.CodeInternalError,
			protocol.ErrInternal,
			"harness driver returned nil session handle",
			map[string]any{"harness": string(sess.Harness)},
		)
	}

	ls.handle = newHandle
	sess.WorktreeID = targetWT
	sess.Capabilities = newHandle.Capabilities()
	sess.UpdatedAt = time.Now().UTC()

	if err := o.store.UpdateSession(ctx, sess); err != nil {
		_ = newHandle.Close()
		return protocol.Session{}, err
	}

	var newToken string
	if rtp, ok := newHandle.(adapter.ResumeTokenProvider); ok {
		newToken = strings.TrimSpace(rtp.ResumeToken())
	}
	if newToken == "" && !usedFallbackFresh {
		newToken = curToken
	}
	if newToken != "" {
		_ = o.persistResumeTokenForHarness(ctx, sess.ProjectID, sess.ID, sess.Harness, newToken)
	}
	if usedFallbackFresh && fallbackPacket.PromptText != "" {
		_ = o.queuePendingHandoff(ctx, sess.ProjectID, sess.ID, fallbackPacket.PromptText)
	}

	o.liveMu.Lock()
	o.live[sess.ID] = ls
	o.liveMu.Unlock()

	if env, evErr := o.store.AppendEvent(ctx, sess.ID, "", protocol.EventSessionUpdated, sess); evErr == nil {
		sess.LastSeq = env.Seq
		o.hub.Publish(env)
	}
	return sess, nil
}

// MergeBackChildSession compiles eligible delta events from a forked child thread since
// its fork point (or previous merge-back cursor) and injects the portable handoff back
// into the parent thread (queuing for the next turn or immediately starting a turn).
func (o *Orchestrator) MergeBackChildSession(ctx context.Context, params protocol.MergeBackSessionParams) (protocol.MergeBackSessionResult, error) {
	childID := strings.TrimSpace(params.ChildSessionID)
	if childID == "" {
		return protocol.MergeBackSessionResult{}, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "child_session_id is required", nil)
	}

	child, err := o.store.GetSession(ctx, childID)
	if err != nil {
		return protocol.MergeBackSessionResult{}, err
	}
	if strings.TrimSpace(child.ParentSessionID) == "" || child.ParentSessionID == child.ID {
		return protocol.MergeBackSessionResult{}, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			"child session has no parent_session_id to merge back into",
			map[string]any{"child_session_id": child.ID},
		)
	}

	parent, err := o.store.GetSession(ctx, child.ParentSessionID)
	if err != nil {
		return protocol.MergeBackSessionResult{}, err
	}

	release, err := o.beginExclusiveSessionOp(child.ID, "merge_back")
	if err != nil {
		return protocol.MergeBackSessionResult{}, err
	}
	defer release()

	afterSeq := o.loadSeqMemory(ctx, child.ProjectID, child.ID, mergeBackCursorMemKey)
	if afterSeq == 0 {
		afterSeq = o.loadSeqMemory(ctx, child.ProjectID, child.ID, forkBaseSeqMemKey)
	}

	note := strings.TrimSpace(params.Note)
	packet, err := BuildContextHandoff(ctx, o.store, HandoffBuildOptions{
		SourceSessionID: child.ID,
		SourceHarness:   child.Harness,
		TargetHarness:   parent.Harness,
		Mode:            HandoffModeMergeBack,
		AfterSeq:        afterSeq,
		Note:            note,
	})
	if err != nil {
		return protocol.MergeBackSessionResult{}, err
	}

	queued := false
	if packet.PromptText != "" {
		if err := o.appendPendingHandoff(ctx, parent.ProjectID, parent.ID, packet.PromptText); err != nil {
			return protocol.MergeBackSessionResult{}, err
		}
		queued = true
	}

	suffix, _ := randomPrefixedID("")
	if len(suffix) > 8 {
		suffix = suffix[:8]
	}
	summaryParts := fmt.Sprintf("items=%d files=%d seq=%d..%d", packet.IncludedItems, len(packet.ChangedFiles), packet.FromSeq, packet.ToSeq)
	if note != "" {
		summaryParts = note + " (" + summaryParts + ")"
	}
	wl := protocol.WorkLogPayload{
		EntryID:   fmt.Sprintf("mergeback-%s-%s", child.ID, suffix),
		Kind:      "subagent",
		Title:     "Merged context from child thread: " + child.Title,
		Summary:   compactHandoffText(summaryParts, handoffCompactMaxRunes),
		FilePaths: packet.ChangedFiles,
		Status:    "done",
	}
	if wlEnv, wlErr := o.store.AppendEvent(ctx, parent.ID, "", protocol.EventWorkLogEntry, wl); wlErr == nil {
		o.hub.Publish(wlEnv)
	}

	memSummary := packet.PromptText
	if memSummary == "" {
		memSummary = fmt.Sprintf("Merged context from child thread %s (%s): no new delta items since seq %d", child.Title, child.ID, afterSeq)
	}
	_ = o.store.UpsertMemory(ctx, store.MemoryEntry{
		ProjectID: parent.ProjectID,
		SessionID: parent.ID,
		Scope:     "session",
		Key:       "merge_back:" + child.ID,
		Content:   memSummary,
		Tags:      []string{"merge_back", child.ID},
		UpdatedAt: time.Now().UTC(),
	})

	if packet.ToSeq > afterSeq {
		if err := o.saveSeqMemory(ctx, child.ProjectID, child.ID, mergeBackCursorMemKey, packet.ToSeq); err != nil {
			return protocol.MergeBackSessionResult{}, err
		}
	}

	if params.StartTurn {
		release()
		turnPrompt := fmt.Sprintf("Review and integrate the merged context from child thread %q (%s).", child.Title, child.ID)
		if note != "" {
			turnPrompt += " " + note
		}
		turnID, startErr := o.StartTurn(ctx, protocol.StartTurnParams{
			SessionID: parent.ID,
			Prompt:    turnPrompt,
		}, "")
		if startErr != nil {
			return protocol.MergeBackSessionResult{}, startErr
		}
		return protocol.MergeBackSessionResult{
			ParentSessionID:   parent.ID,
			ChildSessionID:    child.ID,
			Handoff:           packet,
			TurnID:            turnID,
			QueuedForNextTurn: false,
		}, nil
	}

	return protocol.MergeBackSessionResult{
		ParentSessionID:   parent.ID,
		ChildSessionID:    child.ID,
		Handoff:           packet,
		QueuedForNextTurn: queued,
	}, nil
}

// PreviewHandoff builds a budgeted portable context handoff preview for params.SessionID
// without mutating any session or runtime cursor state.
func (o *Orchestrator) PreviewHandoff(ctx context.Context, params protocol.HandoffPreviewParams) (protocol.ContextHandoffPacket, error) {
	sessionID := strings.TrimSpace(params.SessionID)
	if sessionID == "" {
		return protocol.ContextHandoffPacket{}, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "session_id is required", nil)
	}
	if params.TargetHarness != "" && (!params.TargetHarness.Valid() || params.TargetHarness == protocol.HarnessPTY) {
		return protocol.ContextHandoffPacket{}, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			fmt.Sprintf("unsupported structured session harness %q", params.TargetHarness),
			map[string]any{"harness": string(params.TargetHarness)},
		)
	}

	sess, err := o.store.GetSession(ctx, sessionID)
	if err != nil {
		return protocol.ContextHandoffPacket{}, err
	}

	afterSeq := params.AfterSeq
	mode := HandoffModeFull
	if afterSeq > 0 {
		mode = HandoffModeDelta
	} else if params.TargetHarness != "" && params.TargetHarness != sess.Harness {
		if o.loadResumeTokenForHarness(ctx, sess.ProjectID, sess.ID, params.TargetHarness) != "" {
			mode = HandoffModeDelta
			afterSeq = o.loadSeqMemory(ctx, sess.ProjectID, sess.ID, handoffCursorKeyForHarness(params.TargetHarness))
		}
	}

	return BuildContextHandoff(ctx, o.store, HandoffBuildOptions{
		SourceSessionID: sess.ID,
		SourceHarness:   sess.Harness,
		TargetHarness:   params.TargetHarness,
		Mode:            mode,
		AfterSeq:        afterSeq,
		TokenCap:        params.TokenCap,
	})
}

// CloseSession terminates a live SessionHandle (if running) and cancels pending approvals.
func (o *Orchestrator) CloseSession(sessionID string) error {
	o.approvals.CancelSessionApprovals(sessionID)

	o.liveMu.Lock()
	ls, ok := o.live[sessionID]
	if ok {
		delete(o.live, sessionID)
	}
	o.liveMu.Unlock()

	if !ok || ls.handle == nil {
		return nil
	}
	return ls.handle.Close()
}

// CloseSessionsInWorktree closes all live SessionHandles bound to worktreePath (or subdirectories)
// so Git worktree removal releases all subprocess working directory locks cleanly.
func (o *Orchestrator) CloseSessionsInWorktree(_ context.Context, worktreePath string) error {
	trimmed := strings.TrimSpace(worktreePath)
	if trimmed == "" {
		return nil
	}
	target := normalizeComparePath(trimmed)

	o.liveMu.Lock()
	var matched []*liveSession
	for id, ls := range o.live {
		if isSubpathOrEqual(normalizeComparePath(ls.worktreePath), target) {
			matched = append(matched, ls)
			delete(o.live, id)
		}
	}
	o.liveMu.Unlock()

	var errs []error
	for _, ls := range matched {
		o.approvals.CancelSessionApprovals(ls.sessionID)
		if ls.handle != nil {
			if err := ls.handle.Close(); err != nil {
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}

// NotifyWorktreeMutated refreshes diff state for all sessions bound to worktreeID
// (used after explicit worktree.apply_hunk / worktree.revert_hunk RPCs).
func (o *Orchestrator) NotifyWorktreeMutated(ctx context.Context, worktreeID string, diffPayload protocol.DiffUpdatedPayload) {
	sessions, err := o.store.ListSessions(ctx, "", false)
	if err != nil {
		return
	}
	for _, sess := range sessions {
		if sess.WorktreeID != worktreeID {
			continue
		}
		if ls, ok := o.getLiveSession(sess.ID); ok {
			ls.mu.Lock()
			ls.lastDiffPatch = diffPayload.Patch
			ls.hasDiffBaseline = true
			ls.mu.Unlock()
		}
		if env, appErr := o.store.AppendEvent(ctx, sess.ID, "", protocol.EventDiffUpdated, diffPayload); appErr == nil {
			o.hub.Publish(env)
		}
	}
}

// Close shuts down background workers and closes all live SessionHandles.
func (o *Orchestrator) Close() error {
	o.bgCancel()
	o.bgWG.Wait()

	o.liveMu.Lock()
	all := make([]*liveSession, 0, len(o.live))
	for id, ls := range o.live {
		all = append(all, ls)
		delete(o.live, id)
	}
	o.liveMu.Unlock()

	var errs []error
	for _, ls := range all {
		o.approvals.CancelSessionApprovals(ls.sessionID)
		if ls.handle != nil {
			if err := ls.handle.Close(); err != nil {
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}

func (o *Orchestrator) ensureLiveSession(ctx context.Context, sessionID string) (*liveSession, protocol.Session, error) {
	sess, err := o.store.GetSession(ctx, sessionID)
	if err != nil {
		return nil, protocol.Session{}, err
	}

	if ls, ok := o.getLiveSession(sessionID); ok {
		return ls, sess, nil
	}

	// Lazy session resumption: respawn subprocess with stored ResumeToken.
	drv, ok := o.lookupDriver(sess.Harness)
	if !ok {
		return nil, protocol.Session{}, protocol.NewRPCError(
			protocol.CodeHarnessUnavailable,
			protocol.ErrHarnessUnavailable,
			fmt.Sprintf("no driver registered for harness %q", sess.Harness),
			map[string]any{"harness": string(sess.Harness)},
		)
	}

	proj, err := o.store.GetProject(ctx, sess.ProjectID)
	if err != nil {
		return nil, protocol.Session{}, err
	}
	wtID, wtPath, err := o.resolveSessionWorktree(ctx, proj, sess.WorktreeID)
	if err != nil {
		return nil, protocol.Session{}, err
	}

	resumeToken := o.loadResumeTokenForHarness(ctx, sess.ProjectID, sess.ID, sess.Harness)

	ls := &liveSession{
		sessionID:    sess.ID,
		projectID:    sess.ProjectID,
		worktreeID:   wtID,
		worktreePath: wtPath,
		harness:      sess.Harness,
		toolKinds:    make(map[string]string),
	}
	sink := &sessionEventSink{
		orch: o,
		ls:   ls,
	}

	handle, err := drv.StartSession(ctx, adapter.SessionConfig{
		SessionID:       sess.ID,
		ResumeToken:     resumeToken,
		WorktreePath:    wtPath,
		Model:           sess.Model,
		ReasoningEffort: sess.ReasoningEffort,
		AccessMode:      sess.AccessMode,
		BinaryOverride:  o.binaryOverrides[strings.ToLower(string(sess.Harness))],
		Sink:            sink,
		Approvals:       o.approvals,
	})
	if err != nil {
		return nil, protocol.Session{}, toRPCError(err)
	}

	ls.handle = handle
	sess.Capabilities = handle.Capabilities()
	_ = o.store.UpdateSession(ctx, sess)
	if rtp, ok := handle.(adapter.ResumeTokenProvider); ok {
		_ = o.persistResumeTokenForHarness(ctx, sess.ProjectID, sess.ID, sess.Harness, rtp.ResumeToken())
	}

	o.liveMu.Lock()
	if existing, raced := o.live[sessionID]; raced {
		o.liveMu.Unlock()
		_ = handle.Close()
		return existing, sess, nil
	}
	o.live[sessionID] = ls
	o.liveMu.Unlock()

	return ls, sess, nil
}

func (o *Orchestrator) lookupDriver(kind protocol.HarnessKind) (adapter.Driver, bool) {
	o.driversMu.RLock()
	d, ok := o.drivers[kind]
	o.driversMu.RUnlock()
	return d, ok
}

func (o *Orchestrator) getLiveSession(sessionID string) (*liveSession, bool) {
	o.liveMu.RLock()
	ls, ok := o.live[sessionID]
	o.liveMu.RUnlock()
	return ls, ok
}

func (o *Orchestrator) resolveApprovalWorkspace(sessionID string) (string, protocol.AccessMode) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return "", ""
	}
	var wtPath string
	if ls, ok := o.getLiveSession(sessionID); ok {
		wtPath = ls.worktreePath
	}
	if o.store == nil {
		return wtPath, ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	sess, err := o.store.GetSession(ctx, sessionID)
	if err != nil {
		return wtPath, ""
	}
	if wtPath == "" {
		if sess.SourceContext != nil && strings.TrimSpace(sess.SourceContext.WorktreePath) != "" {
			wtPath = sess.SourceContext.WorktreePath
		} else if strings.TrimSpace(sess.WorktreeID) != "" {
			if wt, wtErr := o.store.GetWorktree(ctx, sess.WorktreeID); wtErr == nil {
				wtPath = wt.Path
			}
		} else if proj, pErr := o.store.GetProject(ctx, sess.ProjectID); pErr == nil {
			wtPath = proj.RootPath
		}
	}
	return wtPath, sess.AccessMode
}

func (o *Orchestrator) resolveSessionWorktree(ctx context.Context, proj protocol.Project, worktreeID string) (string, string, error) {
	id, path, _, err := o.resolveSessionWorktreeInfo(ctx, proj, worktreeID)
	return id, path, err
}

func (o *Orchestrator) resolveSessionWorktreeInfo(ctx context.Context, proj protocol.Project, worktreeID string) (string, string, *protocol.WorktreeInfo, error) {
	trimmed := strings.TrimSpace(worktreeID)
	if trimmed != "" {
		wt, err := o.store.GetWorktree(ctx, trimmed)
		if err != nil {
			return "", "", nil, err
		}
		return wt.ID, wt.Path, &wt, nil
	}
	wts, err := o.store.ListWorktrees(ctx, proj.ID)
	if err == nil && len(wts) > 0 {
		for i := range wts {
			if wts[i].IsMain {
				wt := wts[i]
				return wt.ID, wt.Path, &wt, nil
			}
		}
		wt := wts[0]
		return wt.ID, wt.Path, &wt, nil
	}
	return "", proj.RootPath, nil, nil
}

func (o *Orchestrator) persistResumeTokenFromHandle(ctx context.Context, projectID, sessionID string, handle adapter.SessionHandle) error {
	rtp, ok := handle.(adapter.ResumeTokenProvider)
	if !ok {
		return nil
	}
	tok := strings.TrimSpace(rtp.ResumeToken())
	if tok == "" {
		return nil
	}
	return o.store.UpsertMemory(ctx, store.MemoryEntry{
		ProjectID: projectID,
		SessionID: sessionID,
		Scope:     "session",
		Key:       resumeTokenMemKey,
		Content:   tok,
		UpdatedAt: time.Now().UTC(),
	})
}

func (o *Orchestrator) saveHarnessResumeTokenOnly(ctx context.Context, projectID, sessionID string, harness protocol.HarnessKind, token string) error {
	tok := strings.TrimSpace(token)
	if tok == "" || harness == "" {
		return nil
	}
	return o.store.UpsertMemory(ctx, store.MemoryEntry{
		ProjectID: projectID,
		SessionID: sessionID,
		Scope:     "session",
		Key:       resumeTokenKeyForHarness(harness),
		Content:   tok,
		UpdatedAt: time.Now().UTC(),
	})
}

// persistResumeTokenForHarness persists token under both per-harness `resume_token:<harness>`
// and legacy `resume_token` so multi-harness switching and legacy inspections both stay consistent.
func (o *Orchestrator) persistResumeTokenForHarness(ctx context.Context, projectID, sessionID string, harness protocol.HarnessKind, token string) error {
	tok := strings.TrimSpace(token)
	if tok == "" {
		return nil
	}
	now := time.Now().UTC()
	if harness != "" {
		if err := o.store.UpsertMemory(ctx, store.MemoryEntry{
			ProjectID: projectID,
			SessionID: sessionID,
			Scope:     "session",
			Key:       resumeTokenKeyForHarness(harness),
			Content:   tok,
			UpdatedAt: now,
		}); err != nil {
			return err
		}
	}
	return o.store.UpsertMemory(ctx, store.MemoryEntry{
		ProjectID: projectID,
		SessionID: sessionID,
		Scope:     "session",
		Key:       resumeTokenMemKey,
		Content:   tok,
		UpdatedAt: now,
	})
}

// loadResumeTokenForHarness checks `resume_token:<harness>` first, then falls back to legacy
// `resume_token` ONLY if the session's current stored harness matches `harness`.
func (o *Orchestrator) loadResumeTokenForHarness(ctx context.Context, projectID, sessionID string, harness protocol.HarnessKind) string {
	if harness != "" {
		if entry, ok, err := o.store.GetMemory(ctx, projectID, sessionID, "session", resumeTokenKeyForHarness(harness)); err == nil && ok {
			if tok := strings.TrimSpace(entry.Content); tok != "" {
				return tok
			}
		}
	}
	sess, err := o.store.GetSession(ctx, sessionID)
	if err != nil || (harness != "" && sess.Harness != harness) {
		return ""
	}
	if entry, ok, err := o.store.GetMemory(ctx, projectID, sessionID, "session", resumeTokenMemKey); err == nil && ok {
		return strings.TrimSpace(entry.Content)
	}
	return ""
}

func (o *Orchestrator) loadSeqMemory(ctx context.Context, projectID, sessionID, key string) uint64 {
	entry, ok, err := o.store.GetMemory(ctx, projectID, sessionID, "session", key)
	if err != nil || !ok {
		return 0
	}
	val, parseErr := strconv.ParseUint(strings.TrimSpace(entry.Content), 10, 64)
	if parseErr != nil {
		return 0
	}
	return val
}

func (o *Orchestrator) saveSeqMemory(ctx context.Context, projectID, sessionID, key string, seq uint64) error {
	return o.store.UpsertMemory(ctx, store.MemoryEntry{
		ProjectID: projectID,
		SessionID: sessionID,
		Scope:     "session",
		Key:       key,
		Content:   strconv.FormatUint(seq, 10),
		UpdatedAt: time.Now().UTC(),
	})
}

func (o *Orchestrator) queuePendingHandoff(ctx context.Context, projectID, sessionID, text string) error {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return nil
	}
	return o.store.UpsertMemory(ctx, store.MemoryEntry{
		ProjectID: projectID,
		SessionID: sessionID,
		Scope:     "session",
		Key:       pendingHandoffMemKey,
		Content:   trimmed,
		UpdatedAt: time.Now().UTC(),
	})
}

func (o *Orchestrator) appendPendingHandoff(ctx context.Context, projectID, sessionID, text string) error {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return nil
	}
	existing := o.loadPendingHandoff(ctx, projectID, sessionID)
	combined := trimmed
	if existing != "" {
		combined = existing + "\n\n" + trimmed
	}
	return o.queuePendingHandoff(ctx, projectID, sessionID, combined)
}

func (o *Orchestrator) loadPendingHandoff(ctx context.Context, projectID, sessionID string) string {
	entry, ok, err := o.store.GetMemory(ctx, projectID, sessionID, "session", pendingHandoffMemKey)
	if err != nil || !ok {
		return ""
	}
	return strings.TrimSpace(entry.Content)
}

func (o *Orchestrator) clearPendingHandoff(ctx context.Context, projectID, sessionID string) error {
	return o.store.DeleteMemory(ctx, projectID, sessionID, "session", pendingHandoffMemKey)
}

func (o *Orchestrator) ensureTurnStartedLogged(ctx context.Context, ls *liveSession, ts *turnState) error {
	return o.logTurnStarted(ctx, ls, ts, "", nil, true)
}

func (o *Orchestrator) logTurnStarted(
	ctx context.Context,
	ls *liveSession,
	ts *turnState,
	turnID string,
	customPayload any,
	useDefaultPayload bool,
) error {
	if ls == nil || ts == nil {
		return nil
	}
	ts.logMu.Lock()
	defer ts.logMu.Unlock()

	ls.mu.Lock()
	if ts.turnStartedEmitted {
		ls.mu.Unlock()
		return nil
	}
	if ls.activeTurn != ts {
		ls.mu.Unlock()
		return protocol.NewRPCError(
			protocol.CodeConflict,
			protocol.ErrInvalidParams,
			"turn is no longer active",
			map[string]any{"session_id": ls.sessionID, "turn_id": ts.turnID},
		)
	}
	if turnID == "" {
		turnID = ts.turnID
	}
	payload := customPayload
	if useDefaultPayload {
		payload = protocol.TurnStartedPayload{
			TurnID:      ts.turnID,
			Prompt:      ts.prompt,
			Attachments: ts.attachments,
		}
	} else if ts.hadPendingHandoff {
		// Ensure adapters that echo req.Prompt into EventTurnStarted still record the
		// clean user prompt on the canonical timeline without raw handoff preamble XML.
		if p, ok := decodeAs[protocol.TurnStartedPayload](customPayload); ok {
			p.Prompt = ts.prompt
			if p.TurnID == "" {
				p.TurnID = ts.turnID
			}
			payload = p
		}
	}
	clientMsgID := ts.clientMsgID
	ls.mu.Unlock()

	enriched, err := withOptionalClientMsgID(payload, clientMsgID)
	if err != nil {
		return err
	}
	env, err := o.store.AppendEvent(ctx, ls.sessionID, turnID, protocol.EventTurnStarted, enriched)
	if err != nil {
		return err
	}

	ls.mu.Lock()
	ts.turnStartedEmitted = true
	ls.mu.Unlock()

	o.hub.Publish(env)
	return nil
}

func (o *Orchestrator) ensureTurnSteeredLogged(ctx context.Context, ls *liveSession, st *steerState) error {
	return o.logTurnSteered(ctx, ls, st, "", nil, true)
}

func (o *Orchestrator) logTurnSteered(
	ctx context.Context,
	ls *liveSession,
	st *steerState,
	turnID string,
	customPayload any,
	useDefaultPayload bool,
) error {
	if ls == nil || st == nil {
		return nil
	}
	st.logMu.Lock()
	defer st.logMu.Unlock()

	ls.mu.Lock()
	if st.turnSteeredEmitted {
		ls.mu.Unlock()
		return nil
	}
	if ls.pendingSteer != st {
		ls.mu.Unlock()
		return protocol.NewRPCError(
			protocol.CodeConflict,
			protocol.ErrInvalidParams,
			"steer is no longer active",
			map[string]any{"session_id": ls.sessionID, "turn_id": st.turnID},
		)
	}
	if turnID == "" {
		turnID = st.turnID
	}
	payload := customPayload
	if useDefaultPayload {
		payload = protocol.TurnSteeredPayload{
			TurnID:      st.turnID,
			Instruction: st.instruction,
			Annotations: st.annotations,
		}
	}
	clientMsgID := st.clientMsgID
	ls.mu.Unlock()

	enriched, err := withOptionalClientMsgID(payload, clientMsgID)
	if err != nil {
		return err
	}
	env, err := o.store.AppendEvent(ctx, ls.sessionID, turnID, protocol.EventTurnSteered, enriched)
	if err != nil {
		return err
	}

	ls.mu.Lock()
	st.turnSteeredEmitted = true
	if ls.pendingSteer == st {
		ls.pendingSteer = nil
	}
	ls.mu.Unlock()

	o.hub.Publish(env)
	return nil
}

func (o *Orchestrator) triggerBackgroundDiffRefresh(ls *liveSession, turnID string) {
	if o.worktreeMgr == nil || strings.TrimSpace(ls.worktreePath) == "" {
		return
	}
	if o.bgCtx.Err() != nil {
		return
	}
	o.bgWG.Add(1)
	go func() {
		defer o.bgWG.Done()
		ls.diffMu.Lock()
		defer ls.diffMu.Unlock()

		if o.bgCtx.Err() != nil {
			return
		}
		// Let an already-started short git diff finish naturally instead of forcibly
		// terminating git mid-flight (on Windows, terminating the git.exe shim can
		// leave a child process holding stdout/stderr pipes open).
		gitCtx, gitCancel := context.WithTimeout(context.Background(), 3*time.Second)
		diffPayload, err := o.worktreeMgr.Diff(gitCtx, ls.worktreePath)
		gitCancel()
		if err != nil || o.bgCtx.Err() != nil {
			return
		}
		if ls.worktreeID != "" {
			diffPayload.WorktreeID = ls.worktreeID
		}

		diffCtx, cancel := context.WithTimeout(o.bgCtx, 5*time.Second)
		defer cancel()

		ls.mu.Lock()
		unchanged := (ls.hasDiffBaseline && ls.lastDiffPatch == diffPayload.Patch) ||
			(!ls.hasDiffBaseline && diffPayload.Patch == "")
		ls.lastDiffPatch = diffPayload.Patch
		ls.hasDiffBaseline = true
		ls.mu.Unlock()

		if ls.worktreeID != "" {
			if wt, wtErr := o.store.GetWorktree(diffCtx, ls.worktreeID); wtErr == nil {
				wt.Additions = diffPayload.TotalAdditions
				wt.Deletions = diffPayload.TotalDeletions
				wt.ChangedFiles = len(diffPayload.Files)
				wt.Dirty = diffPayload.Patch != "" || len(diffPayload.Files) > 0
				wt.UpdatedAt = time.Now().UTC()
				_ = o.store.UpsertWorktree(diffCtx, wt)
			}
		}

		if unchanged {
			return
		}
		if ls.worktreeID == "" {
			if env, appErr := o.store.AppendEvent(diffCtx, ls.sessionID, turnID, protocol.EventDiffUpdated, diffPayload); appErr == nil {
				o.hub.Publish(env)
			}
			return
		}

		// Shared-worktree diff fan-out: notify ALL non-archived sibling sessions bound to ls.worktreeID.
		sessions, listErr := o.store.ListSessions(diffCtx, ls.projectID, false)
		if listErr != nil {
			if env, appErr := o.store.AppendEvent(diffCtx, ls.sessionID, turnID, protocol.EventDiffUpdated, diffPayload); appErr == nil {
				o.hub.Publish(env)
			}
			return
		}
		emittedSelf := false
		for _, sess := range sessions {
			if sess.WorktreeID != ls.worktreeID {
				continue
			}
			evTurnID := ""
			if sess.ID == ls.sessionID {
				evTurnID = turnID
				emittedSelf = true
			} else if sib, ok := o.getLiveSession(sess.ID); ok && sib != nil {
				sib.mu.Lock()
				sib.lastDiffPatch = diffPayload.Patch
				sib.hasDiffBaseline = true
				sib.mu.Unlock()
			}
			if env, appErr := o.store.AppendEvent(diffCtx, sess.ID, evTurnID, protocol.EventDiffUpdated, diffPayload); appErr == nil {
				o.hub.Publish(env)
			}
		}
		if !emittedSelf {
			if env, appErr := o.store.AppendEvent(diffCtx, ls.sessionID, turnID, protocol.EventDiffUpdated, diffPayload); appErr == nil {
				o.hub.Publish(env)
			}
		}
	}()
}

type sessionEventSink struct {
	orch *Orchestrator
	ls   *liveSession
}

func (s *sessionEventSink) Emit(ctx context.Context, typ protocol.EventType, turnID string, payload any) error {
	s.ls.mu.Lock()
	active := s.ls.activeTurn
	if turnID == "" && active != nil && typ != protocol.EventSessionCreated && typ != protocol.EventSessionUpdated {
		turnID = active.turnID
	}
	if turnID != "" && typ != protocol.EventSessionCreated && typ != protocol.EventSessionUpdated {
		if _, aborted := s.ls.abortedTurns[turnID]; aborted {
			s.ls.mu.Unlock()
			return errors.New("daemon: turn aborted")
		}
	}
	needFlushStart := active != nil && !active.turnStartedEmitted &&
		typ != protocol.EventTurnStarted && typ != protocol.EventSessionCreated && typ != protocol.EventSessionUpdated
	s.ls.mu.Unlock()

	if needFlushStart {
		if err := s.orch.ensureTurnStartedLogged(ctx, s.ls, active); err != nil {
			return err
		}
	}

	outPayload := payload

	switch typ {
	case protocol.EventTurnStarted:
		s.ls.mu.Lock()
		var ts *turnState
		if s.ls.activeTurn != nil && (turnID == "" || s.ls.activeTurn.turnID == turnID) {
			ts = s.ls.activeTurn
		}
		s.ls.mu.Unlock()
		if ts != nil {
			return s.orch.logTurnStarted(ctx, s.ls, ts, turnID, payload, false)
		}

	case protocol.EventTurnSteered:
		s.ls.mu.Lock()
		st := s.ls.pendingSteer
		if st != nil && turnID != "" && st.turnID != turnID {
			st = nil
		}
		hasActiveTurn := s.ls.activeTurn != nil
		s.ls.mu.Unlock()
		if st != nil {
			return s.orch.logTurnSteered(ctx, s.ls, st, turnID, payload, false)
		}
		if !hasActiveTurn {
			return protocol.NewRPCError(
				protocol.CodeConflict,
				protocol.ErrInvalidParams,
				"turn is no longer active",
				map[string]any{"session_id": s.ls.sessionID, "turn_id": turnID},
			)
		}

	case protocol.EventApprovalRequested:
		if req, ok := decodeAs[protocol.ApprovalRequest](payload); ok {
			classifyReq := req
			classifyReq.Boundary = ""
			classified := protocol.ClassifyApprovalBoundary(classifyReq, s.ls.worktreePath)
			if req.Boundary == "" || req.Boundary == protocol.BoundaryWorkspaceWrite {
				req.Boundary = classified
				outPayload = req
			}
			if s.orch.approvals.RecordSinkApprovalRequested(req) {
				return nil
			}
		}

	case protocol.EventApprovalResolved:
		if res, ok := decodeAs[protocol.ApprovalResolution](payload); ok {
			if s.orch.approvals.WasApprovalResolvedLogged(res.ApprovalID) {
				return nil
			}
		}

	case protocol.EventSessionUpdated:
		if updated, ok := decodeAs[protocol.Session](payload); ok {
			if cur, err := s.orch.store.GetSession(ctx, s.ls.sessionID); err == nil {
				if strings.TrimSpace(updated.Title) != "" {
					cur.Title = updated.Title
				}
				if updated.Harness.Valid() && updated.Harness != protocol.HarnessPTY {
					cur.Harness = updated.Harness
				}
				if strings.TrimSpace(updated.WorktreeID) != "" {
					cur.WorktreeID = updated.WorktreeID
				}
				if strings.TrimSpace(updated.Model) != "" {
					cur.Model = updated.Model
				}
				if strings.TrimSpace(updated.ReasoningEffort) != "" {
					cur.ReasoningEffort = updated.ReasoningEffort
				}
				if updated.AccessMode != "" {
					cur.AccessMode = updated.AccessMode
				}
				if updated.Capabilities != (protocol.Capabilities{}) {
					cur.Capabilities = updated.Capabilities
				}
				cur.UpdatedAt = time.Now().UTC()
				_ = s.orch.store.UpdateSession(ctx, cur)
			}
		}

	case protocol.EventToolCallStarted:
		if tc, ok := decodeAs[protocol.ToolCallPayload](payload); ok && tc.ToolCallID != "" {
			s.ls.mu.Lock()
			s.ls.toolKinds[tc.ToolCallID] = tc.Kind
			s.ls.mu.Unlock()
		}

	case protocol.EventDiffUpdated:
		if diff, ok := decodeAs[protocol.DiffUpdatedPayload](payload); ok {
			s.ls.mu.Lock()
			s.ls.lastDiffPatch = diff.Patch
			s.ls.hasDiffBaseline = true
			s.ls.mu.Unlock()
		}
	}

	env, err := s.orch.store.AppendEvent(ctx, s.ls.sessionID, turnID, typ, outPayload)
	if err != nil {
		return err
	}
	s.orch.hub.Publish(env)

	switch typ {
	case protocol.EventTurnCompleted:
		stopReason := ""
		if completed, ok := decodeAs[protocol.TurnCompletedPayload](payload); ok {
			stopReason = completed.StopReason
		}
		var nextQueued *queuedTurn
		s.ls.mu.Lock()
		if s.ls.activeTurn != nil && (turnID == "" || s.ls.activeTurn.turnID == turnID) {
			s.ls.activeTurn = nil
		}
		if stopReason != "cancelled" && len(s.ls.queuedTurns) > 0 {
			item := s.ls.queuedTurns[0]
			s.ls.queuedTurns = s.ls.queuedTurns[1:]
			s.ls.dispatchingCount++
			nextQueued = &item
		}
		s.ls.mu.Unlock()
		harness := s.ls.harness
		if s.ls.handle != nil {
			if hk := s.ls.handle.Kind(); hk != "" {
				harness = hk
			}
			if rtp, ok := s.ls.handle.(adapter.ResumeTokenProvider); ok {
				_ = s.orch.persistResumeTokenForHarness(ctx, s.ls.projectID, s.ls.sessionID, harness, rtp.ResumeToken())
			}
		}
		if harness != "" {
			_ = s.orch.saveSeqMemory(ctx, s.ls.projectID, s.ls.sessionID, handoffCursorKeyForHarness(harness), env.Seq)
		}
		s.orch.triggerBackgroundDiffRefresh(s.ls, turnID)
		if nextQueued != nil {
			s.orch.triggerQueuedTurnDispatch(s.ls, *nextQueued)
		}

	case protocol.EventToolCallUpdated:
		if tc, ok := decodeAs[protocol.ToolCallUpdatePayload](payload); ok && tc.Status == "done" {
			s.ls.mu.Lock()
			kind := s.ls.toolKinds[tc.ToolCallID]
			s.ls.mu.Unlock()
			isMutating := tc.Additions > 0 || tc.Deletions > 0 || len(tc.Locations) > 0 ||
				(kind != "read" && kind != "search")
			if isMutating {
				s.orch.triggerBackgroundDiffRefresh(s.ls, turnID)
			}
		}
	}

	return nil
}

func withOptionalClientMsgID(payload any, clientMsgID string) (any, error) {
	if strings.TrimSpace(clientMsgID) == "" {
		return payload, nil
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("daemon: marshal turn payload: %w", err)
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil {
		return nil, fmt.Errorf("daemon: decode turn payload object: %w", err)
	}
	if obj == nil {
		obj = make(map[string]json.RawMessage)
	}
	msgIDBytes, err := json.Marshal(clientMsgID)
	if err != nil {
		return nil, err
	}
	obj["client_msg_id"] = json.RawMessage(msgIDBytes)
	merged, err := json.Marshal(obj)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(merged), nil
}

func decodeAs[T any](v any) (T, bool) {
	if direct, ok := v.(T); ok {
		return direct, true
	}
	if ptr, ok := v.(*T); ok && ptr != nil {
		return *ptr, true
	}
	var zero T
	raw, err := json.Marshal(v)
	if err != nil {
		return zero, false
	}
	if err := json.Unmarshal(raw, &zero); err != nil {
		return zero, false
	}
	return zero, true
}

func (o *Orchestrator) triggerQueuedTurnDispatch(ls *liveSession, item queuedTurn) {
	if o.bgCtx.Err() != nil {
		ls.mu.Lock()
		if ls.dispatchingCount > 0 {
			ls.dispatchingCount--
		}
		ls.mu.Unlock()
		return
	}
	o.bgWG.Add(1)
	go func() {
		defer o.bgWG.Done()
		released := false
		releaseOnce := func() {
			if !released {
				released = true
				if ls.dispatchingCount > 0 {
					ls.dispatchingCount--
				}
			}
		}
		defer func() {
			if !released {
				ls.mu.Lock()
				releaseOnce()
				ls.mu.Unlock()
			}
		}()

		if o.bgCtx.Err() != nil {
			return
		}
		env, err := o.store.AppendEvent(o.bgCtx, ls.sessionID, "", protocol.EventTurnQueued, protocol.TurnQueuedPayload{
			QueueID:     item.queueID,
			SessionID:   ls.sessionID,
			Prompt:      item.prompt,
			Attachments: slices.Clone(item.attachments),
			Action:      "dispatched",
			Position:    0,
		})
		if err == nil {
			o.hub.Publish(env)
		}
		_, _ = o.startTurnOnLive(o.bgCtx, ls, protocol.StartTurnParams{
			SessionID:   ls.sessionID,
			Prompt:      item.prompt,
			Attachments: item.attachments,
		}, "", releaseOnce)
	}()
}

func deriveHandoffTitle(goal, parentTitle string) string {
	trimmedGoal := strings.TrimSpace(goal)
	if trimmedGoal != "" {
		firstLine := strings.SplitN(trimmedGoal, "\n", 2)[0]
		firstLine = strings.Join(strings.Fields(firstLine), " ")
		runes := []rune(firstLine)
		if len(runes) > 80 {
			return string(runes[:79]) + "…"
		}
		if firstLine != "" {
			return firstLine
		}
	}
	base := strings.TrimSpace(parentTitle)
	if base == "" {
		return "Handoff Thread"
	}
	return base + " (handoff)"
}

func formatPlanRevisionPrompt(steps []protocol.PlanStep, note string) string {
	var b strings.Builder
	b.WriteString("The user has updated the execution plan. Please follow this revised plan:\n")
	for i, st := range steps {
		fmt.Fprintf(&b, "%d. [%s] %s\n", i+1, st.Status, st.Title)
	}
	if trimmed := strings.TrimSpace(note); trimmed != "" {
		b.WriteByte('\n')
		b.WriteString("Note: ")
		b.WriteString(trimmed)
	}
	return strings.TrimSpace(b.String())
}

func formatAnnotationsPrompt(userPrompt string, annotations []protocol.InlineAnnotation) string {
	var b strings.Builder
	b.WriteString("Please address the following inline diff review annotations:\n")
	for _, ann := range annotations {
		side := ann.Side
		if side == "" {
			side = "new"
		}
		fmt.Fprintf(&b, "<diff_review_note file=%q side=%q line=\"%d\">\n%s\n</diff_review_note>\n",
			ann.FilePath, side, ann.Line, strings.TrimSpace(ann.Comment))
	}
	if trimmed := strings.TrimSpace(userPrompt); trimmed != "" {
		b.WriteByte('\n')
		b.WriteString(trimmed)
	}
	return strings.TrimSpace(b.String())
}

func normalizeComparePath(p string) string {
	clean := filepath.Clean(p)
	if abs, err := filepath.Abs(clean); err == nil {
		clean = abs
	}
	if realPath, err := filepath.EvalSymlinks(clean); err == nil {
		clean = realPath
	}
	clean = filepath.Clean(clean)
	if runtime.GOOS == "windows" {
		clean = strings.ToLower(clean)
	}
	return clean
}

func isSubpathOrEqual(candidate, root string) bool {
	if candidate == "" || root == "" {
		return false
	}
	if candidate == root {
		return true
	}
	rel, err := filepath.Rel(root, candidate)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func toRPCError(err error) error {
	if err == nil {
		return nil
	}
	var rpcErr *protocol.RPCError
	if errors.As(err, &rpcErr) && rpcErr != nil {
		return rpcErr
	}
	return protocol.NewRPCError(protocol.CodeInternalError, protocol.ErrInternal, err.Error(), nil)
}
