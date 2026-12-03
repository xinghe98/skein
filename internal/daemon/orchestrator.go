package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/internal/store"
	"github.com/xinghe98/skein/internal/worktree"
	"github.com/xinghe98/skein/pkg/protocol"
)

const resumeTokenMemKey = "resume_token"

type turnState struct {
	turnID             string
	prompt             string
	attachments        []protocol.ContextAttachment
	clientMsgID        string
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

type liveSession struct {
	sessionID    string
	projectID    string
	worktreeID   string
	worktreePath string
	handle       adapter.SessionHandle

	mu              sync.Mutex
	activeTurn      *turnState
	pendingSteer    *steerState
	abortedTurns    map[string]struct{}
	toolKinds       map[string]string
	lastDiffPatch   string
	hasDiffBaseline bool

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

	liveMu sync.RWMutex
	live   map[string]*liveSession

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
		bgCtx:           bgCtx,
		bgCancel:        bgCancel,
	}
	for _, d := range cfg.Drivers {
		o.RegisterDriver(d)
	}
	return o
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

// CreateSession initializes a new session, spawns its harness SessionHandle, persists
// initial state + ResumeToken, and emits EventSessionCreated.
func (o *Orchestrator) CreateSession(ctx context.Context, params protocol.CreateSessionParams) (protocol.Session, error) {
	return o.createOrForkSession(ctx, params, "", "")
}

// ForkSession forks an existing session into a new child session (verifying Capabilities.CanFork).
func (o *Orchestrator) ForkSession(ctx context.Context, parentSessionID, worktreeID, title string) (protocol.Session, error) {
	parent, err := o.store.GetSession(ctx, strings.TrimSpace(parentSessionID))
	if err != nil {
		return protocol.Session{}, err
	}
	if !parent.Capabilities.CanFork {
		return protocol.Session{}, protocol.NewRPCError(
			protocol.CodeCapabilityUnsupported,
			protocol.ErrCapabilityUnsupported,
			"harness session does not support fork",
			map[string]any{"session_id": parent.ID, "harness": string(parent.Harness)},
		)
	}
	targetWT := strings.TrimSpace(worktreeID)
	if targetWT == "" {
		targetWT = parent.WorktreeID
	}
	forkTitle := strings.TrimSpace(title)
	if forkTitle == "" {
		forkTitle = parent.Title + " (fork)"
	}
	parentResume := o.loadResumeToken(ctx, parent.ProjectID, parent.ID)
	return o.createOrForkSession(ctx, protocol.CreateSessionParams{
		ProjectID:  parent.ProjectID,
		WorktreeID: targetWT,
		Title:      forkTitle,
		Harness:    parent.Harness,
		Model:      parent.Model,
		AccessMode: parent.AccessMode,
	}, parent.ID, parentResume)
}

func (o *Orchestrator) createOrForkSession(
	ctx context.Context,
	params protocol.CreateSessionParams,
	parentSessionID string,
	seedResumeToken string,
) (protocol.Session, error) {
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

	proj, err := o.store.GetProject(ctx, params.ProjectID)
	if err != nil {
		return protocol.Session{}, err
	}

	wtID, wtPath, err := o.resolveSessionWorktree(ctx, proj, params.WorktreeID)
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
	sess := protocol.Session{
		ID:              sessID,
		ProjectID:       proj.ID,
		WorktreeID:      wtID,
		HostID:          o.hostID,
		ParentSessionID: parentSessionID,
		Title:           title,
		Harness:         params.Harness,
		Model:           strings.TrimSpace(params.Model),
		AccessMode:      accessMode,
		Status:          protocol.SessionIdle,
		CreatedAt:       now,
		UpdatedAt:       now,
	}

	ls := &liveSession{
		sessionID:    sessID,
		projectID:    proj.ID,
		worktreeID:   wtID,
		worktreePath: wtPath,
		toolKinds:    make(map[string]string),
	}
	sink := &sessionEventSink{
		orch: o,
		ls:   ls,
	}

	// Persist initial session row first so any events emitted during StartSession
	// satisfy the foreign-key constraint on session_events(session_id).
	if err := o.store.CreateSession(ctx, sess); err != nil {
		return protocol.Session{}, err
	}

	handle, err := drv.StartSession(ctx, adapter.SessionConfig{
		SessionID:      sessID,
		ResumeToken:    seedResumeToken,
		WorktreePath:   wtPath,
		Model:          sess.Model,
		AccessMode:     sess.AccessMode,
		BinaryOverride: o.binaryOverrides[strings.ToLower(string(params.Harness))],
		Sink:           sink,
		Approvals:      o.approvals,
	})
	if err != nil {
		o.cleanupFailedSessionCreate(ls, sessID)
		return protocol.Session{}, toRPCError(err)
	}

	ls.handle = handle
	sess.Capabilities = handle.Capabilities()
	if err := o.store.UpdateSession(ctx, sess); err != nil {
		o.cleanupFailedSessionCreate(ls, sessID)
		return protocol.Session{}, err
	}

	o.persistResumeTokenFromHandle(ctx, proj.ID, sessID, handle)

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
// with its stored ResumeToken if it is not currently running, and preserving clientMsgID
// verbatim inside the persisted EventTurnStarted JSON payload.
func (o *Orchestrator) StartTurn(ctx context.Context, params protocol.StartTurnParams, clientMsgID string) (string, error) {
	sessionID := strings.TrimSpace(params.SessionID)
	if sessionID == "" {
		return "", protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "session_id is required", nil)
	}
	if strings.TrimSpace(params.Prompt) == "" && len(params.Attachments) == 0 {
		return "", protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "prompt or attachments must not be empty", nil)
	}

	ls, _, err := o.ensureLiveSession(ctx, sessionID)
	if err != nil {
		return "", err
	}

	turnID, err := randomPrefixedID("turn_")
	if err != nil {
		return "", err
	}

	ls.mu.Lock()
	if ls.activeTurn != nil {
		busyTurn := ls.activeTurn.turnID
		ls.mu.Unlock()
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

	if err := ls.handle.StartTurn(ctx, adapter.TurnRequest{
		TurnID:      turnID,
		Prompt:      params.Prompt,
		Attachments: params.Attachments,
	}); err != nil {
		ls.mu.Lock()
		if ls.activeTurn != nil && ls.activeTurn.turnID == turnID {
			ls.activeTurn = nil
		}
		ls.mu.Unlock()
		return "", toRPCError(err)
	}

	if err := o.ensureTurnStartedLogged(ctx, ls, ts); err != nil {
		o.abortUnloggedTurn(ls, ts, turnID)
		return "", err
	}
	return turnID, nil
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
	sessionID = strings.TrimSpace(sessionID)
	modelID = strings.TrimSpace(modelID)
	if sessionID == "" || modelID == "" {
		return protocol.Session{}, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "session_id and model are required", nil)
	}
	sess, err := o.store.GetSession(ctx, sessionID)
	if err != nil {
		return protocol.Session{}, err
	}
	if !sess.Capabilities.SupportsModelSwitch {
		return protocol.Session{}, protocol.NewRPCError(
			protocol.CodeCapabilityUnsupported,
			protocol.ErrCapabilityUnsupported,
			"session harness does not support dynamic model switching",
			map[string]any{"session_id": sessionID, "harness": string(sess.Harness)},
		)
	}
	if ls, ok := o.getLiveSession(sessionID); ok {
		if err := ls.handle.SetModel(ctx, modelID); err != nil {
			return protocol.Session{}, toRPCError(err)
		}
		sess.Capabilities = ls.handle.Capabilities()
	}
	sess.Model = modelID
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

	resumeToken := o.loadResumeToken(ctx, sess.ProjectID, sess.ID)

	ls := &liveSession{
		sessionID:    sess.ID,
		projectID:    sess.ProjectID,
		worktreeID:   wtID,
		worktreePath: wtPath,
		toolKinds:    make(map[string]string),
	}
	sink := &sessionEventSink{
		orch: o,
		ls:   ls,
	}

	handle, err := drv.StartSession(ctx, adapter.SessionConfig{
		SessionID:      sess.ID,
		ResumeToken:    resumeToken,
		WorktreePath:   wtPath,
		Model:          sess.Model,
		AccessMode:     sess.AccessMode,
		BinaryOverride: o.binaryOverrides[strings.ToLower(string(sess.Harness))],
		Sink:           sink,
		Approvals:      o.approvals,
	})
	if err != nil {
		return nil, protocol.Session{}, toRPCError(err)
	}

	ls.handle = handle
	sess.Capabilities = handle.Capabilities()
	_ = o.store.UpdateSession(ctx, sess)
	o.persistResumeTokenFromHandle(ctx, sess.ProjectID, sess.ID, handle)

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

func (o *Orchestrator) resolveSessionWorktree(ctx context.Context, proj protocol.Project, worktreeID string) (string, string, error) {
	trimmed := strings.TrimSpace(worktreeID)
	if trimmed != "" {
		wt, err := o.store.GetWorktree(ctx, trimmed)
		if err != nil {
			return "", "", err
		}
		return wt.ID, wt.Path, nil
	}
	wts, err := o.store.ListWorktrees(ctx, proj.ID)
	if err == nil && len(wts) > 0 {
		for _, wt := range wts {
			if wt.IsMain {
				return wt.ID, wt.Path, nil
			}
		}
		return wts[0].ID, wts[0].Path, nil
	}
	return "", proj.RootPath, nil
}

func (o *Orchestrator) persistResumeTokenFromHandle(ctx context.Context, projectID, sessionID string, handle adapter.SessionHandle) {
	rtp, ok := handle.(adapter.ResumeTokenProvider)
	if !ok {
		return
	}
	tok := strings.TrimSpace(rtp.ResumeToken())
	if tok == "" {
		return
	}
	_ = o.store.UpsertMemory(ctx, store.MemoryEntry{
		ProjectID: projectID,
		SessionID: sessionID,
		Scope:     "session",
		Key:       resumeTokenMemKey,
		Content:   tok,
		UpdatedAt: time.Now().UTC(),
	})
}

func (o *Orchestrator) loadResumeToken(ctx context.Context, projectID, sessionID string) string {
	entries, err := o.store.ListMemories(ctx, projectID, "session")
	if err != nil {
		return ""
	}
	for _, entry := range entries {
		if entry.SessionID == sessionID && entry.Key == resumeTokenMemKey {
			return strings.TrimSpace(entry.Content)
		}
	}
	return ""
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
		diffCtx, cancel := context.WithTimeout(o.bgCtx, 5*time.Second)
		defer cancel()

		diffPayload, err := o.worktreeMgr.Diff(diffCtx, ls.worktreePath)
		if err != nil {
			return
		}
		if ls.worktreeID != "" {
			diffPayload.WorktreeID = ls.worktreeID
		}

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
		if env, appErr := o.store.AppendEvent(diffCtx, ls.sessionID, turnID, protocol.EventDiffUpdated, diffPayload); appErr == nil {
			o.hub.Publish(env)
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
				if strings.TrimSpace(updated.Model) != "" {
					cur.Model = updated.Model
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
		s.ls.mu.Lock()
		if s.ls.activeTurn != nil && (turnID == "" || s.ls.activeTurn.turnID == turnID) {
			s.ls.activeTurn = nil
		}
		s.ls.mu.Unlock()
		s.orch.persistResumeTokenFromHandle(ctx, s.ls.projectID, s.ls.sessionID, s.ls.handle)
		s.orch.triggerBackgroundDiffRefresh(s.ls, turnID)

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
