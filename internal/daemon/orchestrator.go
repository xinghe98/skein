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
	"github.com/xinghe98/skein/internal/office"
	"github.com/xinghe98/skein/internal/store"
	"github.com/xinghe98/skein/internal/worktree"
	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	resumeTokenMemKey            = "resume_token"
	resumeTokenKeyPrefix         = "resume_token:"
	handoffCursorKeyPrefix       = "handoff_cursor:"
	pendingHandoffMemKey         = "pending_handoff"
	sessionTitleLocaleMemKey     = "title_locale"
	sessionTitleUserLockedMemKey = "title_user_locked"

	defaultCommandCacheTTL         = 60 * time.Second
	defaultCommandDiscoveryTimeout = 12 * time.Second
)

type cachedCommandEntry struct {
	commands  []protocol.SlashCommand
	fetchedAt time.Time
}

type sessionCommandMeta struct {
	fromObserver bool
	fetchedAt    time.Time
}

type commandDiscoveryFlight struct {
	done      chan struct{}
	cmds      []protocol.SlashCommand
	fetchedAt time.Time
	err       error
}

func isInternalMemoryKey(key string) bool {
	k := strings.TrimSpace(key)
	switch k {
	case resumeTokenMemKey, pendingHandoffMemKey, sessionTitleLocaleMemKey, sessionTitleUserLockedMemKey, "fork_base_seq", "merge_back_cursor":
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

// SessionEnvBuilder builds scoped per-session environment variables injected into
// every harness subprocess launched by Orchestrator.
type SessionEnvBuilder func(sessionID, projectID string) map[string]string

// DirectRoleDispatchRequest carries a user-initiated `@<role> <task>` direct dispatch
// from Orchestrator to PeerCoordinator without waking or invoking the parent flagship model.
type DirectRoleDispatchRequest struct {
	ParentSessionID string
	ProjectID       string
	ParentTurnID    string
	Role            string
	Prompt          string
	Attachments     []protocol.ContextAttachment // non-role attachments (files/sessions/images)
}

// DirectRoleDispatchHandle tracks an in-flight direct role child run.
type DirectRoleDispatchHandle struct {
	ChildSessionID string
	Done           <-chan DirectRoleDispatchOutcome // closed after child finishes & subagent card settles
}

// DirectRoleDispatchOutcome reports the settled outcome of a direct role run.
type DirectRoleDispatchOutcome struct {
	ChildSessionID string
	Role           string
	Harness        protocol.HarnessKind
	Model          string
	FinalReply     string
	ChangedFiles   []string
	StopReason     string // "end_turn" | "cancelled" | "error"
	ErrorMessage   string
	DurationMs     int64
}

// DirectRoleDispatcher spawns and tracks a child role session for Track A `@role` turns.
type DirectRoleDispatcher interface {
	DispatchDirectRole(ctx context.Context, req DirectRoleDispatchRequest) (DirectRoleDispatchHandle, error)
}

// PeerAwarenessProvider compiles an incremental <skein_workspace_peers> delta block
// for a session turn, returning "" when disabled or unchanged.
type PeerAwarenessProvider interface {
	BuildAmbientPreamble(ctx context.Context, sessionID, projectID string, tokenCap int) string
}

type peerAwarenessPreparer interface {
	prepareAmbientPreamble(ctx context.Context, sessionID, projectID string, tokenCap int) (string, func())
}

type worktreeBaselineMarker interface {
	MarkWorktreeCleanBaseline(worktreeID string)
}

type conflictSteerKey struct {
	targetSessionID string
	otherSessionID  string
	filePath        string
}

type turnState struct {
	turnID                string
	prompt                string
	attachments           []protocol.ContextAttachment
	clientMsgID           string
	hopDepth              int
	startedAt             time.Time
	hasInjectedPreamble   bool
	isDirectRole          bool
	directChildID         string
	directCancelRequested bool
	directCancel          context.CancelFunc
	logMu                 sync.Mutex
	turnStartedEmitted    bool
}

type steerState struct {
	turnID                 string
	instruction            string
	attachments            []protocol.ContextAttachment
	annotations            []protocol.InlineAnnotation
	clientMsgID            string
	hasInjectedAttachments bool
	logMu                  sync.Mutex
	turnSteeredEmitted     bool
}

type queuedTurn struct {
	queueID              string
	prompt               string
	attachments          []protocol.ContextAttachment
	persistedAttachments []protocol.ContextAttachment
	clientMsgID          string
	interruptDispatch    bool
	hopDepth             int
	createdAt            time.Time
}

func (q queuedTurn) eventAttachments() []protocol.ContextAttachment {
	if len(q.persistedAttachments) > 0 {
		return slices.Clone(q.persistedAttachments)
	}
	return stripInlineBinaryAttachments(slices.Clone(q.attachments))
}

type liveSession struct {
	sessionID       string
	projectID       string
	parentSessionID string
	role            string
	ephemeral       bool
	worktreeID      string
	worktreePath    string
	harness         protocol.HarnessKind
	handle          adapter.SessionHandle

	mu                sync.Mutex
	activeTurn        *turnState
	pendingSteers     []*steerState
	queuedTurns       []queuedTurn
	dispatchingCount     int
	backgroundSubagents  int
	backgroundTools      int
	backgroundActivities []protocol.BackgroundActivity
	daemonBgActivities   []protocol.BackgroundActivity
	abortedTurns         map[string]struct{}
	toolKinds         map[string]string
	lastDiffPatch     string
	lastDiffSig       string
	hasDiffBaseline   bool
	diffRefreshActive bool
	diffRefreshDirty  bool
	diffPendingTurnID string
	lastMemoryDigest  string
	titleLocale       string
	titleUserLocked   bool
	titleMetaLoaded   bool

	diffMu sync.Mutex
}

func (ls *liveSession) getHandle() adapter.SessionHandle {
	if ls == nil {
		return nil
	}
	ls.mu.Lock()
	h := ls.handle
	ls.mu.Unlock()
	return h
}

func (ls *liveSession) hasPendingSteerLocked(st *steerState) bool {
	return slices.Contains(ls.pendingSteers, st)
}

func (ls *liveSession) removePendingSteerLocked(st *steerState) {
	if idx := slices.Index(ls.pendingSteers, st); idx >= 0 {
		ls.pendingSteers = slices.Delete(ls.pendingSteers, idx, idx+1)
	}
}

func (ls *liveSession) matchPendingSteerLocked(turnID string) *steerState {
	for _, st := range ls.pendingSteers {
		if st == nil || st.turnSteeredEmitted {
			continue
		}
		if turnID == "" || st.turnID == "" || st.turnID == turnID {
			return st
		}
	}
	return nil
}

// Orchestrator manages registered harness drivers, dynamic model catalogs, live SessionHandles,
// per-session event persistence + fanout, lazy ResumeToken restoration, and automatic Git diff refreshes.
type Orchestrator struct {
	hostID          string
	defaultLocale   string
	store           *store.Store
	hub             *EventHub
	approvals       *ApprovalQueue
	worktreeMgr     *worktree.Manager
	folderTracker   *office.FolderTracker
	officeBackups   *officeBackupGuard
	pricingResolver protocol.PricingResolver
	binaryOverrides map[string]string
	catalogs        *ModelCatalogManager
	quotas          *UsageQuotaManager

	driversMu   sync.RWMutex
	driverOrder []protocol.HarnessKind
	drivers     map[protocol.HarnessKind]adapter.Driver

	probeMu           sync.RWMutex
	lastProbed        map[protocol.HarnessKind]protocol.HarnessInfo
	lastProbedAt      time.Time
	bgRefreshInFlight bool

	onUpdatedMu          sync.RWMutex
	onHarnessesUpdated   func([]protocol.HarnessInfo)
	onUsageQuotasUpdated func(protocol.UsageQuotasUpdatedPayload)
	onSessionTurnStarted func(projectID string)

	peerHooksMu              sync.RWMutex
	sessionEnvBuilder        SessionEnvBuilder
	peerAwareness            PeerAwarenessProvider
	sessionMentionResolver   SessionMentionResolver
	roleMentionResolver      RoleMentionResolver
	directRoleDispatcher     DirectRoleDispatcher
	onSessionClosed          func(sessionID string)
	onEphemeralChildTornDown func(ctx context.Context, parentID, childID, reason string, emitParentWorkLog bool) bool

	conflictSteerMu sync.Mutex
	conflictSteered map[conflictSteerKey]struct{}

	liveMu  sync.RWMutex
	live    map[string]*liveSession
	busyOps map[string]string

	cmdMu           sync.RWMutex
	sessionCommands map[string][]protocol.SlashCommand
	sessionCmdMeta  map[string]sessionCommandMeta
	sessionCmdVer   map[string]uint64
	cmdCache        map[string]cachedCommandEntry
	cmdInFlight     map[string]*commandDiscoveryFlight
	cmdNowFn        func() time.Time
	cmdEmitMu       sync.Mutex

	bgMu     sync.Mutex
	closing  bool
	bgCtx    context.Context
	bgCancel context.CancelFunc
	bgWG     sync.WaitGroup
}

// OrchestratorConfig configures a Session Orchestrator instance.
type OrchestratorConfig struct {
	HomeDir               string
	HostID                string
	Store                 *store.Store
	Hub                   *EventHub
	Approvals                   *ApprovalQueue
	WorktreeMgr                 *worktree.Manager
	FolderTracker               *office.FolderTracker
	BackupBeforeOfficeOverwrite *bool
	PricingResolver             protocol.PricingResolver
	Drivers                []adapter.Driver
	BinaryOverrides       map[string]string
	DefaultLocale         string
	OnHarnessesUpdated     func([]protocol.HarnessInfo)
	OnUsageQuotasUpdated   func(protocol.UsageQuotasUpdatedPayload)
	OnSessionTurnStarted   func(projectID string)
	SessionEnvBuilder      SessionEnvBuilder
	PeerAwarenessProvider  PeerAwarenessProvider
	SessionMentionResolver SessionMentionResolver
	RoleMentionResolver    RoleMentionResolver
	DirectRoleDispatcher   DirectRoleDispatcher
	OnSessionClosed        func(sessionID string)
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
	folderTracker := cfg.FolderTracker
	if folderTracker == nil {
		folderTracker = office.NewFolderTracker()
	}
	backupEnabled := true
	if cfg.BackupBeforeOfficeOverwrite != nil {
		backupEnabled = *cfg.BackupBeforeOfficeOverwrite
	}
	o := &Orchestrator{
		hostID:             cfg.HostID,
		defaultLocale:      strings.TrimSpace(cfg.DefaultLocale),
		store:              cfg.Store,
		hub:                cfg.Hub,
		approvals:          cfg.Approvals,
		worktreeMgr:        cfg.WorktreeMgr,
		folderTracker:      folderTracker,
		officeBackups:      newOfficeBackupGuard(backupEnabled),
		pricingResolver:    cfg.PricingResolver,
		binaryOverrides:    overrides,
		drivers:            make(map[protocol.HarnessKind]adapter.Driver),
		lastProbed:         make(map[protocol.HarnessKind]protocol.HarnessInfo),
		onHarnessesUpdated:     cfg.OnHarnessesUpdated,
		onUsageQuotasUpdated:   cfg.OnUsageQuotasUpdated,
		onSessionTurnStarted:   cfg.OnSessionTurnStarted,
		sessionEnvBuilder:      cfg.SessionEnvBuilder,
		peerAwareness:          cfg.PeerAwarenessProvider,
		sessionMentionResolver: cfg.SessionMentionResolver,
		roleMentionResolver:    cfg.RoleMentionResolver,
		directRoleDispatcher:   cfg.DirectRoleDispatcher,
		onSessionClosed:        cfg.OnSessionClosed,
		conflictSteered:    make(map[conflictSteerKey]struct{}),
		live:               make(map[string]*liveSession),
		busyOps:            make(map[string]string),
		sessionCommands:    make(map[string][]protocol.SlashCommand),
		sessionCmdMeta:     make(map[string]sessionCommandMeta),
		sessionCmdVer:      make(map[string]uint64),
		cmdCache:           make(map[string]cachedCommandEntry),
		cmdInFlight:        make(map[string]*commandDiscoveryFlight),
		cmdNowFn:           func() time.Time { return time.Now().UTC() },
		bgCtx:              bgCtx,
		bgCancel:           bgCancel,
	}
	o.catalogs = NewModelCatalogManager(cfg.HomeDir, o.onCatalogUpdated)
	o.quotas = NewUsageQuotaManager(cfg.HomeDir, o.onQuotaUpdated)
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

// PricingResolver returns the configured PricingResolver (may be nil).
func (o *Orchestrator) PricingResolver() protocol.PricingResolver {
	if o == nil {
		return nil
	}
	return o.pricingResolver
}

// SetBackupBeforeOfficeOverwrite enables or disables automatic pre-overwrite snapshots
// for binary office deliverables.
func (o *Orchestrator) SetBackupBeforeOfficeOverwrite(enabled bool) {
	if o != nil && o.officeBackups != nil {
		o.officeBackups.SetEnabled(enabled)
	}
}

// BackupOfficeFilesBeforeEdit snapshots any existing binary office deliverables in paths
// under workspaceRoot before modification (SHA-256 deduplicated).
func (o *Orchestrator) BackupOfficeFilesBeforeEdit(workspaceRoot string, paths []string) {
	if o == nil || o.officeBackups == nil || len(paths) == 0 {
		return
	}
	for _, p := range paths {
		o.officeBackups.BackupFileIfChanged(workspaceRoot, p, "pre_edit", true)
	}
}

// ModelCatalogs returns the ModelCatalogManager bound to this Orchestrator.
func (o *Orchestrator) ModelCatalogs() *ModelCatalogManager {
	return o.catalogs
}

// UsageQuotas returns the UsageQuotaManager bound to this Orchestrator.
func (o *Orchestrator) UsageQuotas() *UsageQuotaManager {
	return o.quotas
}

// SetCatalogHomeDir configures the disk cache base directory for dynamic model catalogs.
func (o *Orchestrator) SetCatalogHomeDir(homeDir string) {
	if o.catalogs != nil {
		o.catalogs.SetHomeDir(homeDir)
	}
}

// SetOnHarnessesUpdated registers the callback invoked whenever harness model catalogs update.
func (o *Orchestrator) SetOnHarnessesUpdated(fn func([]protocol.HarnessInfo)) {
	o.onUpdatedMu.Lock()
	o.onHarnessesUpdated = fn
	o.onUpdatedMu.Unlock()
}

// SetOnUsageQuotasUpdated registers the callback invoked whenever subscription quota snapshots update.
func (o *Orchestrator) SetOnUsageQuotasUpdated(fn func(protocol.UsageQuotasUpdatedPayload)) {
	o.onUpdatedMu.Lock()
	o.onUsageQuotasUpdated = fn
	o.onUpdatedMu.Unlock()
}

// SetOnSessionTurnStarted registers a non-blocking callback invoked whenever a turn begins
// on a session (used for lazy background project logo detection).
func (o *Orchestrator) SetOnSessionTurnStarted(fn func(projectID string)) {
	o.onUpdatedMu.Lock()
	o.onSessionTurnStarted = fn
	o.onUpdatedMu.Unlock()
}

func (o *Orchestrator) notifySessionTurnStarted(projectID string) {
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return
	}
	o.onUpdatedMu.RLock()
	fn := o.onSessionTurnStarted
	o.onUpdatedMu.RUnlock()
	if fn != nil {
		fn(projectID)
	}
}

// SetSessionEnvBuilder installs the builder that supplies scoped ExtraEnv for harness subprocesses.
func (o *Orchestrator) SetSessionEnvBuilder(fn SessionEnvBuilder) {
	o.peerHooksMu.Lock()
	o.sessionEnvBuilder = fn
	o.peerHooksMu.Unlock()
}

// SetPeerAwarenessProvider installs the provider that compiles incremental ambient peer XML.
func (o *Orchestrator) SetPeerAwarenessProvider(p PeerAwarenessProvider) {
	o.peerHooksMu.Lock()
	o.peerAwareness = p
	o.peerHooksMu.Unlock()
}

// SetSessionMentionResolver installs the resolver that hydrates explicit @session
// ContextAttachments into bounded XML context for harness turns.
func (o *Orchestrator) SetSessionMentionResolver(r SessionMentionResolver) {
	o.peerHooksMu.Lock()
	o.sessionMentionResolver = r
	o.peerHooksMu.Unlock()
}

// SetRoleMentionResolver installs the resolver that hydrates explicit @role
// ContextAttachments in compound orchestration turns into compact XML instructions.
func (o *Orchestrator) SetRoleMentionResolver(r RoleMentionResolver) {
	o.peerHooksMu.Lock()
	o.roleMentionResolver = r
	o.peerHooksMu.Unlock()
}

// SetDirectRoleDispatcher installs the dispatcher for Track A leading single `@role` turns.
func (o *Orchestrator) SetDirectRoleDispatcher(d DirectRoleDispatcher) {
	o.peerHooksMu.Lock()
	o.directRoleDispatcher = d
	o.peerHooksMu.Unlock()
}

func (o *Orchestrator) getDirectRoleDispatcher() DirectRoleDispatcher {
	if o == nil {
		return nil
	}
	o.peerHooksMu.RLock()
	d := o.directRoleDispatcher
	o.peerHooksMu.RUnlock()
	return d
}

func (o *Orchestrator) shouldUseDirectRoleDispatch(
	prompt string,
	attachments []protocol.ContextAttachment,
	ephemeral bool,
	hopDepth int,
) (string, string, bool) {
	if ephemeral || hopDepth > 0 || o.getDirectRoleDispatcher() == nil {
		return "", "", false
	}
	return protocol.ParseDirectRoleDispatch(prompt, attachments)
}

// SetOnSessionClosed installs a cleanup callback invoked whenever a session is closed or rolled back.
func (o *Orchestrator) SetOnSessionClosed(fn func(sessionID string)) {
	o.peerHooksMu.Lock()
	o.onSessionClosed = fn
	o.peerHooksMu.Unlock()
}

// SetOnEphemeralChildTornDown installs a hook notified when an ephemeral child session
// is torn down due to parent cancel/close/sleep/archive/delete cascade.
func (o *Orchestrator) SetOnEphemeralChildTornDown(fn func(ctx context.Context, parentID, childID, reason string, emitParentWorkLog bool) bool) {
	o.peerHooksMu.Lock()
	o.onEphemeralChildTornDown = fn
	o.peerHooksMu.Unlock()
}

func (o *Orchestrator) notifyEphemeralChildTornDown(ctx context.Context, parentID, childID, reason string, emitParentWorkLog bool) bool {
	o.peerHooksMu.RLock()
	fn := o.onEphemeralChildTornDown
	o.peerHooksMu.RUnlock()
	if fn == nil {
		return false
	}
	return fn(ctx, parentID, childID, reason, emitParentWorkLog)
}

func (o *Orchestrator) notifySessionClosed(sessionID string) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return
	}
	o.clearConflictSteerForSession(sessionID)
	o.peerHooksMu.RLock()
	fn := o.onSessionClosed
	o.peerHooksMu.RUnlock()
	if fn != nil {
		fn(sessionID)
	}
}

func (o *Orchestrator) buildSessionConfig(
	sessionID string,
	projectID string,
	resumeToken string,
	worktreePath string,
	harness protocol.HarnessKind,
	model string,
	reasoningEffort string,
	accessMode protocol.AccessMode,
	sink adapter.EventSink,
) adapter.SessionConfig {
	var extraEnv map[string]string
	o.peerHooksMu.RLock()
	envBuilder := o.sessionEnvBuilder
	o.peerHooksMu.RUnlock()
	if envBuilder != nil {
		if built := envBuilder(sessionID, projectID); len(built) > 0 {
			extraEnv = make(map[string]string, len(built))
			for k, v := range built {
				extraEnv[k] = v
			}
		}
	}
	return adapter.SessionConfig{
		SessionID:       sessionID,
		ResumeToken:     resumeToken,
		WorktreePath:    worktreePath,
		Model:           model,
		ReasoningEffort: reasoningEffort,
		AccessMode:      accessMode,
		ExtraEnv:        extraEnv,
		BinaryOverride:  o.binaryOverrides[strings.ToLower(string(harness))],
		Sink:            sink,
		Approvals:       o.approvals,
	}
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

	o.probeMu.Lock()
	delete(o.lastProbed, kind)
	o.probeMu.Unlock()
}

const (
	defaultDriverProbeTimeout = 3 * time.Second
	defaultProbeCacheTTL      = 60 * time.Second
)

func (o *Orchestrator) orderedDrivers() []adapter.Driver {
	o.driversMu.RLock()
	ordered := make([]adapter.Driver, 0, len(o.driverOrder))
	for _, k := range o.driverOrder {
		if d, ok := o.drivers[k]; ok {
			ordered = append(ordered, d)
		}
	}
	o.driversMu.RUnlock()
	return ordered
}

func (o *Orchestrator) getLastProbed(kind protocol.HarnessKind) (protocol.HarnessInfo, bool) {
	o.probeMu.RLock()
	info, ok := o.lastProbed[kind]
	o.probeMu.RUnlock()
	if !ok {
		return protocol.HarnessInfo{}, false
	}
	return cloneHarnessInfo(info), true
}

func (o *Orchestrator) setLastProbed(info protocol.HarnessInfo) {
	o.probeMu.Lock()
	o.lastProbed[info.Kind] = cloneHarnessInfo(info)
	o.probeMu.Unlock()
}

func (o *Orchestrator) probeDrivers(ctx context.Context, drivers []adapter.Driver) []protocol.HarnessInfo {
	results := make([]protocol.HarnessInfo, len(drivers))
	var wg sync.WaitGroup
	for i, drv := range drivers {
		wg.Add(1)
		go func(idx int, d adapter.Driver) {
			defer wg.Done()
			probeCtx, cancel := context.WithTimeout(ctx, defaultDriverProbeTimeout)
			defer cancel()
			info, err := d.Probe(probeCtx)
			if info.Kind == "" {
				info.Kind = d.Kind()
			}
			if err != nil {
				info.Available = false
			}
			enrichHarnessDescriptorMeta(&info, d)
			o.setLastProbed(info)
			results[idx] = cloneHarnessInfo(info)
		}(i, drv)
	}
	wg.Wait()
	return results
}

func applyCatalogSnapshot(info *protocol.HarnessInfo, snap CatalogSnapshot) {
	info.Models = cloneModelInfos(snap.Models)
	info.CatalogStatus = snap.Status
	info.CatalogError = snap.Error
	if snap.FetchedAt != nil {
		ts := snap.FetchedAt.UTC()
		info.ModelsFetchedAt = &ts
	} else {
		info.ModelsFetchedAt = nil
	}
}

// ProbeAll probes all registered harness drivers in parallel (bounded 3s per driver) without
// blocking on slow model catalog discovery. For available ModelDiscoverer drivers, matching
// disk caches are hydrated synchronously while missing or expired catalogs refresh in the
// background and push NotifyHarnessesUpdated upon completion.
func (o *Orchestrator) ProbeAll(ctx context.Context) []protocol.HarnessInfo {
	ordered := o.orderedDrivers()
	if len(ordered) == 0 {
		return []protocol.HarnessInfo{}
	}

	results := make([]protocol.HarnessInfo, len(ordered))
	var wg sync.WaitGroup
	for i, drv := range ordered {
		wg.Add(1)
		go func(idx int, d adapter.Driver) {
			defer wg.Done()
			probeCtx, cancel := context.WithTimeout(ctx, defaultDriverProbeTimeout)
			info, err := d.Probe(probeCtx)
			cancel()
			if info.Kind == "" {
				info.Kind = d.Kind()
			}
			if err != nil {
				info.Available = false
			}
			enrichHarnessDescriptorMeta(&info, d)
			o.setLastProbed(info)

			if disc, isDisc := d.(adapter.ModelDiscoverer); isDisc {
				if info.Available {
					snap := o.catalogs.SnapshotAndTriggerAsync(ctx, info.Kind, disc)
					applyCatalogSnapshot(&info, snap)
				} else {
					info.Models = nil
					info.CatalogStatus = ""
					info.CatalogError = ""
					info.ModelsFetchedAt = nil
				}
			} else {
				if liveSnap, hasLive := o.catalogs.CachedSnapshot(info.Kind); hasLive && len(liveSnap.Models) > 0 {
					applyCatalogSnapshot(&info, liveSnap)
				} else if len(info.Models) > 0 && info.CatalogStatus == "" {
					info.CatalogStatus = CatalogStatusReady
				}
			}
			results[idx] = cloneHarnessInfo(info)
		}(i, drv)
	}
	wg.Wait()
	// Reconcile each available harness with the latest in-memory catalog snapshot after all
	// driver probes finish so a fast driver whose background discovery already completed while
	// slower drivers were probing is never returned with a stale "loading" status.
	for i, drv := range ordered {
		if !results[i].Available {
			continue
		}
		if _, isDisc := drv.(adapter.ModelDiscoverer); isDisc {
			if snap, hasSnap := o.catalogs.CachedSnapshot(results[i].Kind); hasSnap {
				applyCatalogSnapshot(&results[i], snap)
			}
		} else if liveSnap, hasLive := o.catalogs.CachedSnapshot(results[i].Kind); hasLive && len(liveSnap.Models) > 0 {
			applyCatalogSnapshot(&results[i], liveSnap)
		}
		results[i] = cloneHarnessInfo(results[i])
		o.enrichHarnessContextWindows(&results[i])
	}
	if ctx.Err() == nil {
		o.probeMu.Lock()
		o.lastProbedAt = time.Now()
		o.probeMu.Unlock()
	}
	return results
}

// ProbeAllFast returns cached harness probe snapshots reconciled with current in-memory
// model catalogs without re-spawning CLI `--version` subprocesses on every auth.handshake.
// If any registered driver has not yet been probed, it falls through to a full ProbeAll.
// When the probe cache TTL (60s) has elapsed, it returns the cached snapshot immediately
// and triggers a single-flight background ProbeAll that broadcasts harnesses.updated if
// any harness availability, version, capabilities, catalog status, or models changed.
func (o *Orchestrator) ProbeAllFast(ctx context.Context) []protocol.HarnessInfo {
	ordered := o.orderedDrivers()
	if len(ordered) == 0 {
		return []protocol.HarnessInfo{}
	}

	results := make([]protocol.HarnessInfo, len(ordered))
	o.probeMu.RLock()
	lastProbedAt := o.lastProbedAt
	allCached := !lastProbedAt.IsZero()
	if allCached {
		for i, drv := range ordered {
			info, ok := o.lastProbed[drv.Kind()]
			if !ok {
				allCached = false
				break
			}
			results[i] = cloneHarnessInfo(info)
		}
	}
	o.probeMu.RUnlock()

	if !allCached {
		return o.ProbeAll(ctx)
	}

	for i, drv := range ordered {
		kind := drv.Kind()
		if _, isDisc := drv.(adapter.ModelDiscoverer); isDisc {
			if results[i].Available {
				if snap, hasSnap := o.catalogs.CachedSnapshot(kind); hasSnap {
					applyCatalogSnapshot(&results[i], snap)
				} else {
					results[i].Models = nil
					results[i].CatalogStatus = ""
					results[i].CatalogError = ""
					results[i].ModelsFetchedAt = nil
				}
			} else {
				results[i].Models = nil
				results[i].CatalogStatus = ""
				results[i].CatalogError = ""
				results[i].ModelsFetchedAt = nil
			}
		} else {
			if liveSnap, hasLive := o.catalogs.CachedSnapshot(kind); hasLive && len(liveSnap.Models) > 0 {
				applyCatalogSnapshot(&results[i], liveSnap)
			} else if len(results[i].Models) > 0 && results[i].CatalogStatus == "" {
				results[i].CatalogStatus = CatalogStatusReady
			}
		}
		results[i] = cloneHarnessInfo(results[i])
		o.enrichHarnessContextWindows(&results[i])
	}

	if time.Since(lastProbedAt) >= defaultProbeCacheTTL {
		o.triggerBgProbeRefresh(results)
	}
	return results
}

func (o *Orchestrator) triggerBgProbeRefresh(prev []protocol.HarnessInfo) {
	o.probeMu.Lock()
	if o.bgRefreshInFlight {
		o.probeMu.Unlock()
		return
	}
	o.bgRefreshInFlight = true
	o.probeMu.Unlock()

	prevSnapshot := make([]protocol.HarnessInfo, len(prev))
	for i, h := range prev {
		prevSnapshot[i] = cloneHarnessInfo(h)
	}

	started := o.goBg(func() {
		defer func() {
			o.probeMu.Lock()
			o.bgRefreshInFlight = false
			o.probeMu.Unlock()
		}()
		if o.bgCtx.Err() != nil {
			return
		}
		updated := o.ProbeAll(o.bgCtx)
		if o.bgCtx.Err() != nil {
			return
		}
		if !harnessesInfoEqual(prevSnapshot, updated) {
			o.emitHarnessesUpdated(updated)
		}
	})
	if !started {
		o.probeMu.Lock()
		o.bgRefreshInFlight = false
		o.probeMu.Unlock()
	}
}

func harnessesInfoEqual(a, b []protocol.HarnessInfo) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		x, y := a[i], b[i]
		if x.Kind != y.Kind ||
			x.DisplayName != y.DisplayName ||
			x.Available != y.Available ||
			x.Version != y.Version ||
			x.BinaryPath != y.BinaryPath ||
			x.Capabilities != y.Capabilities ||
			x.CatalogStatus != y.CatalogStatus ||
			x.CatalogError != y.CatalogError ||
			!modelInfosEqual(x.Models, y.Models) {
			return false
		}
	}
	return true
}

func modelInfosEqual(a, b []protocol.ModelInfo) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		x, y := a[i], b[i]
		if x.ID != y.ID ||
			x.DisplayName != y.DisplayName ||
			x.Provider != y.Provider ||
			x.ReasoningEffort != y.ReasoningEffort ||
			x.Default != y.Default ||
			x.ContextWindow != y.ContextWindow ||
			!slices.Equal(x.Efforts, y.Efforts) {
			return false
		}
	}
	return true
}

func (o *Orchestrator) enrichHarnessContextWindows(info *protocol.HarnessInfo) {
	if o == nil || info == nil || len(info.Models) == 0 {
		return
	}
	for i := range info.Models {
		if info.Models[i].ContextWindow > 0 {
			continue
		}
		if ctxWin := protocol.LookupModelContextWindowWithResolver(info.Models[i].ID, o.pricingResolver); ctxWin > 0 {
			info.Models[i].ContextWindow = ctxWin
		}
	}
}

// PrewarmModelCatalogs triggers a non-blocking background probe and async model catalog warmup
// bound to the Orchestrator's lifecycle context so Shutdown/Close cleans up with zero leaked goroutines.
func (o *Orchestrator) PrewarmModelCatalogs() {
	o.goBg(func() {
		if o.bgCtx.Err() != nil {
			return
		}
		_ = o.ProbeAll(o.bgCtx)
	})
}

// RefreshHarnessModels refreshes dynamic model catalogs for targetKind (or all available
// discoverable harnesses in parallel when targetKind is empty), broadcasts NotifyHarnessesUpdated
// to connected clients, and returns the complete updated []protocol.HarnessInfo slice.
func (o *Orchestrator) RefreshHarnessModels(
	ctx context.Context,
	targetKind protocol.HarnessKind,
	force bool,
) ([]protocol.HarnessInfo, error) {
	if targetKind != "" {
		if !targetKind.Valid() || targetKind == protocol.HarnessPTY {
			return nil, protocol.NewRPCError(
				protocol.CodeInvalidParams,
				protocol.ErrInvalidParams,
				fmt.Sprintf("unsupported structured harness %q", targetKind),
				map[string]any{"harness": string(targetKind)},
			)
		}
		if _, ok := o.lookupDriver(targetKind); !ok {
			return nil, protocol.NewRPCError(
				protocol.CodeHarnessUnavailable,
				protocol.ErrHarnessUnavailable,
				fmt.Sprintf("no driver registered for harness %q", targetKind),
				map[string]any{"harness": string(targetKind)},
			)
		}
	}

	ordered := o.orderedDrivers()
	if len(ordered) == 0 {
		return []protocol.HarnessInfo{}, nil
	}

	var toProbe []adapter.Driver
	o.probeMu.RLock()
	for _, drv := range ordered {
		_, hasProbed := o.lastProbed[drv.Kind()]
		if targetKind == "" || drv.Kind() == targetKind || !hasProbed {
			toProbe = append(toProbe, drv)
		}
	}
	o.probeMu.RUnlock()

	if len(toProbe) > 0 {
		o.probeDrivers(ctx, toProbe)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if targetKind == "" && len(toProbe) == len(ordered) {
			o.probeMu.Lock()
			o.lastProbedAt = time.Now()
			o.probeMu.Unlock()
		}
	}

	var (
		wg       sync.WaitGroup
		errMu    sync.Mutex
		firstErr error
	)
	for _, drv := range ordered {
		kind := drv.Kind()
		if targetKind != "" && kind != targetKind {
			continue
		}
		disc, ok := drv.(adapter.ModelDiscoverer)
		if !ok {
			continue
		}
		base, hasBase := o.getLastProbed(kind)
		if !hasBase || !base.Available {
			continue
		}
		wg.Add(1)
		go func(k protocol.HarnessKind, d adapter.ModelDiscoverer) {
			defer wg.Done()
			if _, err := o.catalogs.Refresh(ctx, k, d, force); err != nil {
				errMu.Lock()
				if firstErr == nil {
					firstErr = err
				}
				errMu.Unlock()
			}
		}(kind, disc)
	}
	wg.Wait()

	if firstErr != nil && ctx.Err() != nil {
		return nil, ctx.Err()
	}

	list := o.buildCurrentHarnessesSnapshot()
	o.emitHarnessesUpdated(list)
	return list, nil
}

func (o *Orchestrator) buildCurrentHarnessesSnapshot() []protocol.HarnessInfo {
	ordered := o.orderedDrivers()
	if len(ordered) == 0 {
		return []protocol.HarnessInfo{}
	}
	out := make([]protocol.HarnessInfo, len(ordered))
	for i, drv := range ordered {
		kind := drv.Kind()
		info, ok := o.getLastProbed(kind)
		if !ok {
			info = protocol.HarnessInfo{
				Kind:        kind,
				DisplayName: string(kind),
				Available:   true,
			}
		}
		if _, isDisc := drv.(adapter.ModelDiscoverer); isDisc {
			if info.Available {
				if snap, hasSnap := o.catalogs.CachedSnapshot(kind); hasSnap {
					applyCatalogSnapshot(&info, snap)
				} else {
					info.Models = nil
					info.CatalogStatus = ""
					info.CatalogError = ""
					info.ModelsFetchedAt = nil
				}
			} else {
				info.Models = nil
				info.CatalogStatus = ""
				info.CatalogError = ""
				info.ModelsFetchedAt = nil
			}
		} else {
			if liveSnap, hasSnap := o.catalogs.CachedSnapshot(kind); hasSnap && len(liveSnap.Models) > 0 {
				applyCatalogSnapshot(&info, liveSnap)
			} else if len(info.Models) > 0 && info.CatalogStatus == "" {
				info.CatalogStatus = CatalogStatusReady
			}
		}
		out[i] = cloneHarnessInfo(info)
		o.enrichHarnessContextWindows(&out[i])
	}
	return out
}

func (o *Orchestrator) hasUnprobedDrivers(filter protocol.HarnessKind) bool {
	ordered := o.orderedDrivers()
	if len(ordered) == 0 {
		return false
	}
	o.probeMu.RLock()
	defer o.probeMu.RUnlock()
	for _, drv := range ordered {
		kind := drv.Kind()
		if kind == protocol.HarnessPTY {
			continue
		}
		if filter != "" && kind != filter {
			continue
		}
		if _, ok := o.lastProbed[kind]; !ok {
			return true
		}
	}
	return false
}

// ListHarnessesForPeer returns structured harness descriptors (excluding PTY) with host
// BinaryPath scrubbed for least-privilege peer callers. When refresh is true, dynamic
// model catalogs are refreshed via RefreshHarnessModels; otherwise cached snapshots are
// used (falling back to ProbeAll if drivers have not yet been probed).
func (o *Orchestrator) ListHarnessesForPeer(
	ctx context.Context,
	filter protocol.HarnessKind,
	refresh bool,
) ([]protocol.HarnessInfo, error) {
	filter = protocol.HarnessKind(strings.TrimSpace(string(filter)))
	if filter != "" && (!filter.Valid() || filter == protocol.HarnessPTY) {
		return nil, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			fmt.Sprintf("unsupported structured harness %q", filter),
			map[string]any{"harness": string(filter)},
		)
	}

	var (
		list []protocol.HarnessInfo
		err  error
	)
	if refresh {
		list, err = o.RefreshHarnessModels(ctx, filter, true)
		if err != nil {
			return nil, err
		}
	} else if o.hasUnprobedDrivers(filter) {
		list = o.ProbeAll(ctx)
	} else {
		list = o.buildCurrentHarnessesSnapshot()
		if len(list) == 0 {
			list = o.ProbeAll(ctx)
		}
	}

	out := make([]protocol.HarnessInfo, 0, len(list))
	for _, info := range list {
		if info.Kind == protocol.HarnessPTY {
			continue
		}
		if filter != "" && info.Kind != filter {
			continue
		}
		cp := cloneHarnessInfo(info)
		cp.BinaryPath = ""
		out = append(out, cp)
	}
	return out, nil
}

func (o *Orchestrator) emitHarnessesUpdated(harnesses []protocol.HarnessInfo) {
	o.onUpdatedMu.RLock()
	fn := o.onHarnessesUpdated
	o.onUpdatedMu.RUnlock()
	if fn != nil {
		cloned := make([]protocol.HarnessInfo, len(harnesses))
		for i, h := range harnesses {
			cloned[i] = cloneHarnessInfo(h)
		}
		fn(cloned)
	}
}

func (o *Orchestrator) onCatalogUpdated(_ protocol.HarnessKind) {
	o.goBg(func() {
		if o.bgCtx.Err() != nil {
			return
		}
		list := o.buildCurrentHarnessesSnapshot()
		o.emitHarnessesUpdated(list)
	})
}

func quotaHarnessRank(kind protocol.HarnessKind) int {
	return protocol.HarnessQuotaOrder(kind)
}

func enrichHarnessDescriptorMeta(info *protocol.HarnessInfo, d adapter.Driver) {
	if info == nil {
		return
	}
	if desc, ok := protocol.LookupHarnessDescriptor(info.Kind); ok {
		if strings.TrimSpace(info.DisplayName) == "" {
			info.DisplayName = desc.DisplayName
		}
		if strings.TrimSpace(info.ShortLabel) == "" {
			info.ShortLabel = desc.ShortLabel
		}
		if info.Brand == "" {
			info.Brand = desc.Brand
		}
		if info.Order == 0 {
			info.Order = desc.Order
		}
	} else {
		if strings.TrimSpace(info.DisplayName) == "" {
			info.DisplayName = string(info.Kind)
		}
		if strings.TrimSpace(info.ShortLabel) == "" {
			info.ShortLabel = info.DisplayName
		}
	}
	if d != nil {
		if _, ok := d.(adapter.QuotaFetcher); ok {
			info.SupportsQuotas = true
		}
		if upg, ok := d.(adapter.HarnessUpgrader); ok {
			info.SupportsUpgrade = true
			if plan, err := upg.ResolveUpgradePlan(context.Background(), nil); err == nil {
				info.SupportsUpgrade = plan.SupportsUpgrade
				info.SupportsUpgradeCheck = plan.SupportsCheck
			}
		}
	}
}

// StructuredHarnessKinds returns all registered structured harness kinds (merged with
// protocol.CanonicalStructuredHarnesses) in stable canonical order.
func (o *Orchestrator) StructuredHarnessKinds() []protocol.HarnessKind {
	seen := map[protocol.HarnessKind]struct{}{}
	var out []protocol.HarnessKind
	for _, k := range protocol.CanonicalStructuredHarnesses() {
		seen[k] = struct{}{}
		out = append(out, k)
	}
	for _, drv := range o.orderedDrivers() {
		k := drv.Kind()
		if k == "" || k == protocol.HarnessPTY {
			continue
		}
		if _, exists := seen[k]; !exists {
			seen[k] = struct{}{}
			out = append(out, k)
		}
	}
	return out
}

func (o *Orchestrator) orderedQuotaDrivers(filter protocol.HarnessKind) []adapter.Driver {
	ordered := o.orderedDrivers()
	filtered := make([]adapter.Driver, 0, len(ordered))
	for _, drv := range ordered {
		if drv == nil {
			continue
		}
		kind := drv.Kind()
		if kind == protocol.HarnessPTY {
			continue
		}
		if filter != "" && kind != filter {
			continue
		}
		filtered = append(filtered, drv)
	}
	slices.SortStableFunc(filtered, func(a, b adapter.Driver) int {
		ra, rb := quotaHarnessRank(a.Kind()), quotaHarnessRank(b.Kind())
		if ra < rb {
			return -1
		}
		if ra > rb {
			return 1
		}
		return 0
	})
	return filtered
}

func (o *Orchestrator) quotaDisplayName(kind protocol.HarnessKind) string {
	if info, ok := o.getLastProbed(kind); ok && strings.TrimSpace(info.DisplayName) != "" {
		return strings.TrimSpace(info.DisplayName)
	}
	return defaultHarnessDisplayName(kind)
}

// GetUsageQuotas returns cached subscription quota snapshots across registered harnesses
// (or a single harness when params.Harness is non-empty) and asynchronously triggers
// singleflight background probes for missing/stale harnesses outside anti-ban bounds.
func (o *Orchestrator) GetUsageQuotas(ctx context.Context, params protocol.UsageQuotasParams) (protocol.UsageQuotasResult, error) {
	params.Harness = protocol.HarnessKind(strings.TrimSpace(string(params.Harness)))
	if params.Harness != "" && (!params.Harness.Valid() || params.Harness == protocol.HarnessPTY) {
		return protocol.UsageQuotasResult{}, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			fmt.Sprintf("unsupported harness %q", params.Harness),
			map[string]any{"harness": string(params.Harness)},
		)
	}

	drivers := o.orderedQuotaDrivers(params.Harness)
	now := time.Now().UTC()
	if o.quotas != nil {
		now = o.quotas.now()
	}
	if len(drivers) == 0 || o.quotas == nil {
		return protocol.UsageQuotasResult{
			HostID:      o.hostID,
			Entries:     []protocol.UsageQuotaEntry{},
			GeneratedAt: now,
		}, nil
	}

	perDriverEntries := make([][]protocol.UsageQuotaEntry, len(drivers))
	perDriverRefreshing := make([]bool, len(drivers))

	if len(drivers) == 1 {
		d := drivers[0]
		kind := d.Kind()
		fetcher, _ := d.(adapter.QuotaFetcher)
		perDriverEntries[0], perDriverRefreshing[0] = o.quotas.SnapshotAndTriggerAsync(
			ctx,
			kind,
			o.quotaDisplayName(kind),
			fetcher,
			params.ForceRefresh,
		)
	} else {
		var wg sync.WaitGroup
		for i, drv := range drivers {
			wg.Add(1)
			go func(idx int, d adapter.Driver) {
				defer wg.Done()
				kind := d.Kind()
				fetcher, _ := d.(adapter.QuotaFetcher)
				perDriverEntries[idx], perDriverRefreshing[idx] = o.quotas.SnapshotAndTriggerAsync(
					ctx,
					kind,
					o.quotaDisplayName(kind),
					fetcher,
					params.ForceRefresh,
				)
			}(i, drv)
		}
		wg.Wait()
	}

	allEntries := []protocol.UsageQuotaEntry{}
	anyRefreshing := false
	for i := range drivers {
		if perDriverRefreshing[i] {
			anyRefreshing = true
		}
		for _, e := range perDriverEntries[i] {
			if strings.TrimSpace(e.HostID) == "" {
				e.HostID = o.hostID
			}
			if e.Refreshing {
				anyRefreshing = true
			}
			allEntries = append(allEntries, e)
		}
	}

	return protocol.UsageQuotasResult{
		HostID:      o.hostID,
		Entries:     allEntries,
		Refreshing:  anyRefreshing,
		GeneratedAt: o.quotas.now(),
	}, nil
}

// BuildCachedUsageQuotasSnapshot assembles the current in-memory cached quota snapshot
// across registered harnesses in canonical order without spawning any probes.
func (o *Orchestrator) BuildCachedUsageQuotasSnapshot() protocol.UsageQuotasUpdatedPayload {
	now := time.Now().UTC()
	if o.quotas != nil {
		now = o.quotas.now()
	}
	allEntries := []protocol.UsageQuotaEntry{}
	anyRefreshing := false
	if o.quotas != nil {
		for _, drv := range o.orderedQuotaDrivers("") {
			kind := drv.Kind()
			entries := o.quotas.CachedEntries(kind)
			if len(entries) == 0 {
				if _, implementsFetcher := drv.(adapter.QuotaFetcher); !implementsFetcher {
					entries = []protocol.UsageQuotaEntry{
						makeSyntheticQuotaEntry(
							kind,
							o.quotaDisplayName(kind),
							protocol.QuotaStatusUnsupported,
							false,
							"",
							"Harness CLI does not expose a subscription quota endpoint",
						),
					}
				}
			}
			for _, e := range entries {
				if strings.TrimSpace(e.HostID) == "" {
					e.HostID = o.hostID
				}
				if e.Refreshing {
					anyRefreshing = true
				}
				allEntries = append(allEntries, e)
			}
		}
	}
	return protocol.UsageQuotasUpdatedPayload{
		HostID:      o.hostID,
		Entries:     allEntries,
		Refreshing:  anyRefreshing,
		GeneratedAt: now,
	}
}

func (o *Orchestrator) emitUsageQuotasUpdated(payload protocol.UsageQuotasUpdatedPayload) {
	o.onUpdatedMu.RLock()
	fn := o.onUsageQuotasUpdated
	o.onUpdatedMu.RUnlock()
	if fn != nil {
		cp := protocol.UsageQuotasUpdatedPayload{
			HostID:      payload.HostID,
			Entries:     protocol.CloneUsageQuotaEntries(payload.Entries),
			Refreshing:  payload.Refreshing,
			GeneratedAt: payload.GeneratedAt,
		}
		if cp.Entries == nil {
			cp.Entries = []protocol.UsageQuotaEntry{}
		}
		fn(cp)
	}
}

func (o *Orchestrator) onQuotaUpdated(_ protocol.HarnessKind) {
	o.goBg(func() {
		if o.bgCtx.Err() != nil {
			return
		}
		payload := o.BuildCachedUsageQuotasSnapshot()
		o.emitUsageQuotasUpdated(payload)
	})
}

func (o *Orchestrator) goBg(fn func()) bool {
	o.bgMu.Lock()
	if o.closing || o.bgCtx.Err() != nil {
		o.bgMu.Unlock()
		return false
	}
	o.bgWG.Add(1)
	o.bgMu.Unlock()
	go func() {
		defer o.bgWG.Done()
		fn()
	}()
	return true
}

func (o *Orchestrator) attachModelCatalogObserver(kind protocol.HarnessKind, handle adapter.SessionHandle) {
	if o.catalogs == nil || handle == nil {
		return
	}
	obs, ok := handle.(adapter.ModelCatalogObserver)
	if !ok {
		return
	}
	observe := func(ms []protocol.ModelInfo) {
		if len(ms) == 0 {
			return
		}
		var fp string
		if drv, ok := o.lookupDriver(kind); ok {
			if disc, ok := drv.(adapter.ModelDiscoverer); ok {
				fpCtx, cancel := context.WithTimeout(o.bgCtx, defaultFingerprintTimeout)
				if h, err := disc.ContextFingerprint(fpCtx); err == nil {
					fp = strings.TrimSpace(h)
				}
				cancel()
			}
		}
		if fp != "" {
			o.catalogs.ObserveLiveModelsWithHash(kind, fp, ms)
		} else {
			o.catalogs.ObserveLiveModels(kind, ms)
		}
	}
	obs.SetOnModelsChanged(observe)
	if initial := obs.DiscoveredModels(); len(initial) > 0 {
		observe(initial)
	}
}

func (o *Orchestrator) attachQuotaLiveObserver(kind protocol.HarnessKind, handle adapter.SessionHandle) {
	if o.quotas == nil || handle == nil {
		return
	}
	obs, ok := handle.(adapter.QuotaLiveObserver)
	if !ok {
		return
	}
	obs.SetOnQuotasChanged(func(entries []protocol.UsageQuotaEntry) {
		if len(entries) == 0 || o.isClosing() {
			return
		}
		var fp string
		if drv, ok := o.lookupDriver(kind); ok {
			if fetcher, ok := drv.(adapter.QuotaFetcher); ok {
				fpCtx, cancel := context.WithTimeout(o.bgCtx, defaultQuotaFingerprintTimeout)
				if h, err := fetcher.QuotaContextFingerprint(fpCtx); err == nil {
					fp = strings.TrimSpace(h)
				}
				cancel()
			}
		}
		now := o.quotas.now()
		if fp != "" {
			o.quotas.RecordLiveSnapshotWithHash(kind, fp, entries, now)
		} else {
			o.quotas.RecordLiveSnapshot(kind, entries, now)
		}
	})
}

// SetCommandNowFunc overrides the clock used for slash-command cache TTL checks
// (primarily for deterministic tests).
func (o *Orchestrator) SetCommandNowFunc(fn func() time.Time) {
	o.cmdMu.Lock()
	if fn == nil {
		o.cmdNowFn = func() time.Time { return time.Now().UTC() }
	} else {
		o.cmdNowFn = fn
	}
	o.cmdMu.Unlock()
}

func (o *Orchestrator) cmdNow() time.Time {
	o.cmdMu.RLock()
	fn := o.cmdNowFn
	o.cmdMu.RUnlock()
	if fn == nil {
		return time.Now().UTC()
	}
	return fn().UTC()
}

func commandCacheKey(harness protocol.HarnessKind, cwd string) string {
	return string(harness) + "|" + filepath.Clean(cwd)
}

func nonNilSlashCommands(cmds []protocol.SlashCommand) []protocol.SlashCommand {
	if len(cmds) == 0 {
		return []protocol.SlashCommand{}
	}
	return adapter.CloneSlashCommands(cmds)
}

func (o *Orchestrator) isCurrentLiveSession(sessionID string, expected *liveSession) bool {
	if sessionID == "" || expected == nil {
		return false
	}
	o.liveMu.RLock()
	cur, ok := o.live[sessionID]
	o.liveMu.RUnlock()
	return ok && cur == expected
}

func (o *Orchestrator) clearSessionCommands(sessionID string) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return
	}
	o.cmdMu.Lock()
	delete(o.sessionCommands, sessionID)
	delete(o.sessionCmdMeta, sessionID)
	o.sessionCmdVer[sessionID]++
	o.cmdMu.Unlock()
}

func (o *Orchestrator) setLiveSessionCommands(sessionID string, cmds []protocol.SlashCommand) uint64 {
	now := o.cmdNow()
	o.cmdMu.Lock()
	if len(cmds) == 0 {
		delete(o.sessionCommands, sessionID)
		delete(o.sessionCmdMeta, sessionID)
	} else {
		o.sessionCommands[sessionID] = adapter.CloneSlashCommands(cmds)
		o.sessionCmdMeta[sessionID] = sessionCommandMeta{
			fromObserver: true,
			fetchedAt:    now,
		}
	}
	o.sessionCmdVer[sessionID]++
	ver := o.sessionCmdVer[sessionID]
	o.cmdMu.Unlock()
	return ver
}

func (o *Orchestrator) currentSessionCmdVer(sessionID string) uint64 {
	o.cmdMu.RLock()
	ver := o.sessionCmdVer[sessionID]
	o.cmdMu.RUnlock()
	return ver
}

func (o *Orchestrator) emitCommandsUpdated(ctx context.Context, sessionID string, cmds []protocol.SlashCommand) {
	if o.store == nil || o.hub == nil || sessionID == "" {
		return
	}
	env, err := o.store.AppendEvent(ctx, sessionID, "", protocol.EventCommandsUpdated, protocol.CommandsUpdatedPayload{
		Commands: nonNilSlashCommands(cmds),
	})
	if err == nil {
		o.hub.Publish(env)
	}
}

func (o *Orchestrator) attachCommandObserver(sessionID string, handle adapter.SessionHandle) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" || handle == nil {
		return
	}
	obs, ok := handle.(adapter.CommandCatalogObserver)
	if !ok {
		return
	}
	expectedLS, hasLive := o.getLiveSession(sessionID)
	if !hasLive || expectedLS == nil {
		return
	}

	recordAndEmit := func(cmds []protocol.SlashCommand) {
		if !o.isCurrentLiveSession(sessionID, expectedLS) {
			return
		}
		cloned := nonNilSlashCommands(cmds)
		ver := o.setLiveSessionCommands(sessionID, cloned)
		o.goBg(func() {
			o.cmdEmitMu.Lock()
			defer o.cmdEmitMu.Unlock()
			if o.bgCtx.Err() != nil || !o.isCurrentLiveSession(sessionID, expectedLS) {
				return
			}
			if o.currentSessionCmdVer(sessionID) != ver {
				return
			}
			emitCtx, cancel := context.WithTimeout(o.bgCtx, 5*time.Second)
			defer cancel()
			o.emitCommandsUpdated(emitCtx, sessionID, cloned)
		})
	}

	obs.SetOnCommandsChanged(recordAndEmit)
	if initial := obs.DiscoveredCommands(); len(initial) > 0 {
		recordAndEmit(initial)
	}
}

func (o *Orchestrator) lookupSessionCommands(sessionID string, now time.Time) ([]protocol.SlashCommand, bool) {
	o.cmdMu.RLock()
	defer o.cmdMu.RUnlock()
	cmds := o.sessionCommands[sessionID]
	if len(cmds) == 0 {
		return nil, false
	}
	meta := o.sessionCmdMeta[sessionID]
	if !meta.fromObserver && (meta.fetchedAt.IsZero() || now.Sub(meta.fetchedAt) >= defaultCommandCacheTTL) {
		return nil, false
	}
	return adapter.CloneSlashCommands(cmds), true
}

func (o *Orchestrator) resolveSessionCommandCwd(ctx context.Context, sess protocol.Session) (string, error) {
	if wtID := strings.TrimSpace(sess.WorktreeID); wtID != "" {
		wt, err := o.store.GetWorktree(ctx, wtID)
		if err == nil && strings.TrimSpace(wt.Path) != "" {
			return filepath.Clean(wt.Path), nil
		}
	}
	proj, err := o.store.GetProject(ctx, sess.ProjectID)
	if err == nil && strings.TrimSpace(proj.RootPath) != "" {
		return filepath.Clean(proj.RootPath), nil
	}
	if ls, ok := o.getLiveSession(sess.ID); ok && strings.TrimSpace(ls.worktreePath) != "" {
		return filepath.Clean(ls.worktreePath), nil
	}
	if sess.SourceContext != nil && strings.TrimSpace(sess.SourceContext.WorktreePath) != "" {
		return filepath.Clean(sess.SourceContext.WorktreePath), nil
	}
	if err != nil {
		return "", err
	}
	return "", nil
}

// ListSessionCommands returns available agent-native slash commands and workspace skills
// for sessionID, preferring live observer-captured commands, then a 60s TTL singleflight
// per-(harness, cwd) cache backed by adapter.CommandDiscoverer.
func (o *Orchestrator) ListSessionCommands(ctx context.Context, sessionID string) ([]protocol.SlashCommand, error) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return nil, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "session_id is required", nil)
	}

	sess, err := o.store.GetSession(ctx, sessionID)
	if err != nil {
		return nil, err
	}

	if cmds, ok := o.lookupSessionCommands(sessionID, o.cmdNow()); ok {
		return nonNilSlashCommands(cmds), nil
	}

	cwd, err := o.resolveSessionCommandCwd(ctx, sess)
	if err != nil {
		return nil, err
	}

	drv, ok := o.lookupDriver(sess.Harness)
	if !ok {
		return []protocol.SlashCommand{}, nil
	}
	disc, ok := drv.(adapter.CommandDiscoverer)
	if !ok {
		return []protocol.SlashCommand{}, nil
	}

	key := commandCacheKey(sess.Harness, cwd)

	for attempt := 0; attempt < 2; attempt++ {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		now := o.cmdNow()

		o.cmdMu.Lock()
		startVer := o.sessionCmdVer[sessionID]
		if cmds := o.sessionCommands[sessionID]; len(cmds) > 0 {
			meta := o.sessionCmdMeta[sessionID]
			if meta.fromObserver || (!meta.fetchedAt.IsZero() && now.Sub(meta.fetchedAt) < defaultCommandCacheTTL) {
				cloned := nonNilSlashCommands(cmds)
				o.cmdMu.Unlock()
				return cloned, nil
			}
		}
		if entry, cached := o.cmdCache[key]; cached && !entry.fetchedAt.IsZero() && now.Sub(entry.fetchedAt) < defaultCommandCacheTTL {
			cloned := nonNilSlashCommands(entry.commands)
			if len(cloned) > 0 && !o.sessionCmdMeta[sessionID].fromObserver {
				o.sessionCommands[sessionID] = adapter.CloneSlashCommands(cloned)
				o.sessionCmdMeta[sessionID] = sessionCommandMeta{
					fromObserver: false,
					fetchedAt:    entry.fetchedAt,
				}
			}
			o.cmdMu.Unlock()
			return cloned, nil
		}
		if flight, running := o.cmdInFlight[key]; running {
			o.cmdMu.Unlock()
			select {
			case <-flight.done:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
			if flight.err == nil {
				cloned := nonNilSlashCommands(flight.cmds)
				if len(cloned) > 0 {
					o.cmdMu.Lock()
					if o.sessionCmdVer[sessionID] == startVer && !o.sessionCmdMeta[sessionID].fromObserver {
						o.sessionCommands[sessionID] = adapter.CloneSlashCommands(cloned)
						o.sessionCmdMeta[sessionID] = sessionCommandMeta{
							fromObserver: false,
							fetchedAt:    flight.fetchedAt,
						}
					}
					o.cmdMu.Unlock()
				}
				return cloned, nil
			}
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if (errors.Is(flight.err, context.Canceled) || errors.Is(flight.err, context.DeadlineExceeded)) && attempt == 0 {
				continue
			}
			return nil, toRPCError(flight.err)
		}

		flight := &commandDiscoveryFlight{
			done: make(chan struct{}),
		}
		o.cmdInFlight[key] = flight
		o.cmdMu.Unlock()

		discoverCtx, cancel := context.WithTimeout(ctx, defaultCommandDiscoveryTimeout)
		stopBg := context.AfterFunc(o.bgCtx, cancel)

		var (
			discovered []protocol.SlashCommand
			discErr    error
			completed  bool
		)
		func() {
			defer func() {
				stopBg()
				cancel()
				if !completed {
					o.cmdMu.Lock()
					if o.cmdInFlight[key] == flight {
						delete(o.cmdInFlight, key)
					}
					flight.err = errors.New("daemon: command discovery aborted")
					close(flight.done)
					o.cmdMu.Unlock()
				}
			}()
			discovered, discErr = disc.DiscoverCommands(discoverCtx, cwd)
			completed = true
		}()

		if discErr != nil {
			o.cmdMu.Lock()
			if o.cmdInFlight[key] == flight {
				delete(o.cmdInFlight, key)
			}
			flight.err = discErr
			close(flight.done)
			o.cmdMu.Unlock()
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, toRPCError(discErr)
		}

		cloned := nonNilSlashCommands(discovered)
		fetchedAt := o.cmdNow()

		o.cmdMu.Lock()
		o.cmdCache[key] = cachedCommandEntry{
			commands:  adapter.CloneSlashCommands(cloned),
			fetchedAt: fetchedAt,
		}
		if len(cloned) > 0 && o.sessionCmdVer[sessionID] == startVer && !o.sessionCmdMeta[sessionID].fromObserver {
			o.sessionCommands[sessionID] = adapter.CloneSlashCommands(cloned)
			o.sessionCmdMeta[sessionID] = sessionCommandMeta{
				fromObserver: false,
				fetchedAt:    fetchedAt,
			}
		}
		flight.cmds = adapter.CloneSlashCommands(cloned)
		flight.fetchedAt = fetchedAt
		if o.cmdInFlight[key] == flight {
			delete(o.cmdInFlight, key)
		}
		close(flight.done)
		o.cmdMu.Unlock()

		return cloned, nil
	}

	return []protocol.SlashCommand{}, nil
}

type sessionLaunchSpec struct {
	params     protocol.CreateSessionParams
	proj       *protocol.Project
	wtResolved bool
	wtID       string
	wtPath     string
	wtInfo     *protocol.WorktreeInfo
	drv        adapter.Driver
}

// beginExclusiveSessionOp atomically guards a session against concurrent exclusive
// lifecycle operations (set_harness, move_worktree) and active turns,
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
		if ls.activeTurn != nil || ls.dispatchingCount > 0 {
			busyTurn := ""
			if ls.activeTurn != nil {
				busyTurn = ls.activeTurn.turnID
			}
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

func validateAccessMode(mode protocol.AccessMode) error {
	switch mode {
	case "", protocol.AccessAsk, protocol.AccessAutoEdit, protocol.AccessFullAuto, protocol.AccessPlan:
		return nil
	default:
		return protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			fmt.Sprintf("invalid access_mode %q", mode),
			map[string]any{"access_mode": string(mode)},
		)
	}
}

func (o *Orchestrator) createAutoWorktree(ctx context.Context, proj protocol.Project, branch, baseBranch string, requireNewBranch bool) (protocol.WorktreeInfo, bool, error) {
	if o.worktreeMgr == nil {
		return protocol.WorktreeInfo{}, false, protocol.NewRPCError(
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
			return protocol.WorktreeInfo{}, false, err
		}
	}

	branchExistedBefore, err := o.worktreeMgr.BranchExists(ctx, proj.RootPath, branch)
	if err != nil {
		return protocol.WorktreeInfo{}, false, toRPCError(err)
	}
	branchCreated := !branchExistedBefore

	baseDir := filepath.Join(filepath.Dir(proj.RootPath), ".skein-worktrees")
	leaf := sanitizeWorktreeDirName(proj.Name + "-" + branch)
	wtDir := filepath.Join(baseDir, leaf)
	if _, statErr := os.Stat(wtDir); statErr == nil {
		suffix, err := randomPrefixedID("")
		if err != nil {
			return protocol.WorktreeInfo{}, false, err
		}
		wtDir = filepath.Join(baseDir, leaf+"-"+suffix[:6])
	}

	baseRef := strings.TrimSpace(baseBranch)
	if baseRef == "" {
		baseRef = strings.TrimSpace(proj.DefaultBranch)
	}

	wt, err := o.worktreeMgr.Create(ctx, worktree.CreateOptions{
		RepoRoot:         proj.RootPath,
		WorktreeDir:      wtDir,
		Branch:           branch,
		BaseRef:          baseRef,
		RequireNewBranch: requireNewBranch,
	})
	if err != nil {
		return protocol.WorktreeInfo{}, false, toRPCError(err)
	}
	wt.ProjectID = proj.ID
	if err := o.store.UpsertWorktree(ctx, wt); err != nil {
		cleanCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		_ = o.worktreeMgr.Remove(cleanCtx, proj.RootPath, wt.Path, branchCreated)
		cancel()
		return protocol.WorktreeInfo{}, false, err
	}
	return wt, branchCreated, nil
}

func (o *Orchestrator) rollbackAutoWorktree(repoRoot string, wt *protocol.WorktreeInfo, deleteBranch bool) {
	if wt == nil {
		return
	}
	cleanCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if o.worktreeMgr != nil && strings.TrimSpace(repoRoot) != "" && strings.TrimSpace(wt.Path) != "" {
		_ = o.worktreeMgr.Remove(cleanCtx, repoRoot, wt.Path, deleteBranch)
	}
	if o.store != nil && strings.TrimSpace(wt.ID) != "" {
		_ = o.store.DeleteWorktree(cleanCtx, wt.ID)
	}
}

// RollbackSpawnedSession cleanly terminates and deletes a newly created child session
// and rolls back its auto-created worktree (only deleting the Git branch when branchCreated
// is true) if post-create prompt dispatch fails atomically.
func (o *Orchestrator) RollbackSpawnedSession(
	ctx context.Context,
	sessionID string,
	autoRepoRoot string,
	autoWT *protocol.WorktreeInfo,
	branchCreated bool,
) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID != "" {
		_ = o.CloseSession(sessionID)
		cleanCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		_ = o.store.DeleteSession(cleanCtx, sessionID)
		cancel()
		if o.hub != nil {
			if env, err := protocol.NewEventEnvelope(0, 0, sessionID, "", time.Now().UTC(), protocol.EventSessionDeleted, protocol.SessionDeletedPayload{
				SessionID: sessionID,
			}); err == nil && env != nil {
				o.hub.Publish(*env)
			}
		}
	}
	if autoWT != nil {
		o.rollbackAutoWorktree(autoRepoRoot, autoWT, branchCreated)
	}
}

// CreateSession initializes a new session, spawns its harness SessionHandle, persists
// initial state + ResumeToken, and emits EventSessionCreated. When params.CreateWorktree
// is true and params.WorktreeID is empty, a fresh isolated Git worktree is created first.
func (o *Orchestrator) CreateSession(ctx context.Context, params protocol.CreateSessionParams) (protocol.Session, error) {
	sess, _, _, _, err := o.CreateSessionWithOptions(ctx, params, false)
	return sess, err
}

// CreateSessionWithOptions behaves like CreateSession while optionally requiring a brand-new
// Git branch when params.CreateWorktree is true. It returns the created session together with
// any auto-created worktree metadata and whether a new branch was created so callers can roll
// back atomically on post-create dispatch failures.
func (o *Orchestrator) CreateSessionWithOptions(
	ctx context.Context,
	params protocol.CreateSessionParams,
	requireNewBranch bool,
) (protocol.Session, *protocol.WorktreeInfo, string, bool, error) {
	if params.CreateWorktree && strings.TrimSpace(params.WorktreeID) != "" {
		return protocol.Session{}, nil, "", false, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			"worktree_id and create_worktree are mutually exclusive",
			nil,
		)
	}
	if err := validateAccessMode(params.AccessMode); err != nil {
		return protocol.Session{}, nil, "", false, err
	}
	spec := sessionLaunchSpec{
		params: params,
	}
	var (
		createdAutoWT *protocol.WorktreeInfo
		autoRepoRoot  string
		branchCreated bool
	)
	if params.CreateWorktree {
		if strings.TrimSpace(params.ProjectID) == "" {
			return protocol.Session{}, nil, "", false, protocol.NewRPCError(
				protocol.CodeInvalidParams,
				protocol.ErrInvalidParams,
				"project_id is required",
				nil,
			)
		}
		if !params.Harness.Valid() || params.Harness == protocol.HarnessPTY {
			return protocol.Session{}, nil, "", false, protocol.NewRPCError(
				protocol.CodeInvalidParams,
				protocol.ErrInvalidParams,
				fmt.Sprintf("unsupported structured session harness %q", params.Harness),
				map[string]any{"harness": string(params.Harness)},
			)
		}
		drv, ok := o.lookupDriver(params.Harness)
		if !ok {
			return protocol.Session{}, nil, "", false, protocol.NewRPCError(
				protocol.CodeHarnessUnavailable,
				protocol.ErrHarnessUnavailable,
				fmt.Sprintf("no driver registered for harness %q", params.Harness),
				map[string]any{"harness": string(params.Harness)},
			)
		}
		proj, err := o.store.GetProject(ctx, params.ProjectID)
		if err != nil {
			return protocol.Session{}, nil, "", false, err
		}
		if !proj.IsGit() {
			return protocol.Session{}, nil, "", false, gitRequiredRPCError("worktree.create", proj.ID)
		}
		wt, createdBranch, err := o.createAutoWorktree(ctx, proj, params.WorktreeBranch, params.BaseBranch, requireNewBranch)
		if err != nil {
			return protocol.Session{}, nil, "", false, err
		}
		createdAutoWT = &wt
		autoRepoRoot = proj.RootPath
		branchCreated = createdBranch
		params.WorktreeID = wt.ID
		spec.params = params
		spec.proj = &proj
		spec.wtResolved = true
		spec.wtID = wt.ID
		spec.wtPath = wt.Path
		spec.wtInfo = &wt
		spec.drv = drv
	}
	sess, err := o.createSession(ctx, spec)
	if err != nil {
		if createdAutoWT != nil {
			o.rollbackAutoWorktree(autoRepoRoot, createdAutoWT, branchCreated)
		}
		return protocol.Session{}, nil, "", false, err
	}
	return sess, createdAutoWT, autoRepoRoot, branchCreated, nil
}

func (o *Orchestrator) createSession(ctx context.Context, spec sessionLaunchSpec) (protocol.Session, error) {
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
	if err := validateAccessMode(params.AccessMode); err != nil {
		return protocol.Session{}, err
	}
	accessMode := params.AccessMode
	if accessMode == "" {
		accessMode = protocol.AccessFullAuto
	}
	titleLocale := o.resolveSessionTitleLocale(params.Locale)
	title := strings.TrimSpace(params.Title)
	if title == "" || protocol.IsPlaceholderSessionTitle(title) {
		title = protocol.DefaultSessionTitle(titleLocale)
	}

	now := time.Now().UTC()
	branch := ""
	headSHA := ""
	if proj.IsGit() {
		branch = strings.TrimSpace(proj.DefaultBranch)
		if wtInfo != nil {
			if b := strings.TrimSpace(wtInfo.Branch); b != "" {
				branch = b
			}
			headSHA = strings.TrimSpace(wtInfo.HeadCommit)
		}
	}
	sourceCtx := &protocol.SessionSourceContext{
		RepoRoot:     proj.RootPath,
		WorktreePath: wtPath,
		Branch:       branch,
		HeadSHA:      headSHA,
		CapturedAt:   now,
	}

	roleName := protocol.NormalizeRoleName(params.Role)
	parentSessionID := strings.TrimSpace(params.ParentSessionID)
	sess := protocol.Session{
		ID:              sessID,
		ProjectID:       proj.ID,
		WorktreeID:      wtID,
		HostID:          o.hostID,
		ParentSessionID: parentSessionID,
		Role:            roleName,
		Ephemeral:       params.Ephemeral,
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
		sessionID:       sessID,
		projectID:       proj.ID,
		parentSessionID: parentSessionID,
		role:            roleName,
		ephemeral:       params.Ephemeral,
		worktreeID:      wtID,
		worktreePath:    wtPath,
		harness:         params.Harness,
		toolKinds:       make(map[string]string),
		titleLocale:     titleLocale,
		titleMetaLoaded: true,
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
	_ = o.persistSessionTitleLocale(ctx, proj.ID, sessID, titleLocale)

	cfg := o.buildSessionConfig(
		sessID,
		proj.ID,
		"",
		wtPath,
		params.Harness,
		sess.Model,
		sess.ReasoningEffort,
		sess.AccessMode,
		sink,
	)

	handle, err := drv.StartSession(ctx, cfg)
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

	sess.Capabilities = handle.Capabilities()
	if sess.Model == "" {
		if resolved := resolveHandleActiveModel(handle); resolved != "" {
			sess.Model = resolved
		}
	}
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

	o.attachModelCatalogObserver(params.Harness, handle)
	o.attachQuotaLiveObserver(params.Harness, handle)
	o.attachCommandObserver(sessID, handle)
	return sess, nil
}

func (o *Orchestrator) cleanupFailedSessionCreate(ls *liveSession, sessID string) {
	o.clearSessionCommands(sessID)
	if o.approvals != nil {
		o.approvals.CancelSessionApprovals(sessID)
	}

	o.liveMu.Lock()
	if cur, ok := o.live[sessID]; ok && cur == ls {
		delete(o.live, sessID)
	}
	o.liveMu.Unlock()

	if h := ls.getHandle(); h != nil {
		_ = h.Close()
	}

	o.notifySessionClosed(sessID)

	cleanCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = o.store.DeleteSession(cleanCtx, sessID)
}

// StartTurn begins a new user prompt turn, transparently resuming the session subprocess
// with its stored ResumeToken if it is not currently running, injecting any queued portable
// context handoff preamble without truncating the user's prompt, and preserving clientMsgID
// verbatim inside the persisted EventTurnStarted JSON payload.
func (o *Orchestrator) StartTurn(ctx context.Context, params protocol.StartTurnParams, clientMsgID string) (string, error) {
	return o.startTurnWithHop(ctx, params, clientMsgID, 0, true)
}

// StartPeerTurn begins a peer-woken turn on an idle session with the propagated hopDepth.
func (o *Orchestrator) StartPeerTurn(ctx context.Context, params protocol.StartTurnParams, hopDepth int) (string, error) {
	if hopDepth < 0 {
		hopDepth = 0
	}
	return o.startTurnWithHop(ctx, params, "", hopDepth, false)
}

func (o *Orchestrator) startTurnWithHop(ctx context.Context, params protocol.StartTurnParams, clientMsgID string, hopDepth int, autoReactivate bool) (string, error) {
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

	ls, _, err := o.ensureSessionForTurn(ctx, sessionID, params.Prompt, params.Attachments, hopDepth, autoReactivate)
	if err != nil {
		return "", err
	}
	return o.startTurnOnLive(ctx, ls, params, clientMsgID, hopDepth, nil, nil)
}

// ActiveTurnHopDepth returns the peer hop depth of sessionID's active turn (0 for human turns or idle).
func (o *Orchestrator) ActiveTurnHopDepth(sessionID string) int {
	ls, ok := o.getLiveSession(strings.TrimSpace(sessionID))
	if !ok || ls == nil {
		return 0
	}
	ls.mu.Lock()
	depth := 0
	if ls.activeTurn != nil {
		depth = ls.activeTurn.hopDepth
	}
	ls.mu.Unlock()
	return depth
}

// ActiveTurnID returns the active turn ID for sessionID, or "" if idle.
func (o *Orchestrator) ActiveTurnID(sessionID string) string {
	ls, ok := o.getLiveSession(strings.TrimSpace(sessionID))
	if !ok || ls == nil {
		return ""
	}
	ls.mu.Lock()
	var tid string
	if ls.activeTurn != nil {
		tid = ls.activeTurn.turnID
	}
	ls.mu.Unlock()
	return tid
}

// IsSessionRunning reports whether sessionID currently has an active or dispatching turn.
func (o *Orchestrator) IsSessionRunning(sessionID string) bool {
	ls, ok := o.getLiveSession(strings.TrimSpace(sessionID))
	if !ok || ls == nil {
		return false
	}
	ls.mu.Lock()
	running := ls.activeTurn != nil || ls.dispatchingCount > 0
	ls.mu.Unlock()
	return running
}

func (o *Orchestrator) hasPendingApproval(sessionID string) bool {
	if o == nil || o.approvals == nil {
		return false
	}
	return o.approvals.HasPending(sessionID)
}

// IsSessionWorking reports whether sessionID is actively executing a turn ("working" state)
// and NOT paused waiting for user approval. Only working sessions participate in live peer
// collaboration, file-overlap detection, and conflict auto-steering.
func (o *Orchestrator) IsSessionWorking(sessionID string) bool {
	sid := strings.TrimSpace(sessionID)
	if sid == "" || o == nil {
		return false
	}
	if !o.IsSessionRunning(sid) {
		return false
	}
	return !o.hasPendingApproval(sid)
}

// CanAutoSleepEphemeralSession reports whether sessionID is currently a live ephemeral
// session safe to auto-sleep: present in o.live, ephemeral, no busyOp, no pending user
// approval, no active turn, no dispatching turn, and no queued turns.
func (o *Orchestrator) CanAutoSleepEphemeralSession(sessionID string) bool {
	sid := strings.TrimSpace(sessionID)
	if sid == "" || o == nil {
		return false
	}
	o.liveMu.RLock()
	defer o.liveMu.RUnlock()
	if o.busyOps[sid] != "" {
		return false
	}
	ls, ok := o.live[sid]
	if !ok || ls == nil || !ls.ephemeral {
		return false
	}
	ls.mu.Lock()
	busy := ls.activeTurn != nil || ls.dispatchingCount > 0 || len(ls.queuedTurns) > 0
	ls.mu.Unlock()
	if busy {
		return false
	}
	return !o.hasPendingApproval(sid)
}

// AutoSleepEphemeralIfIdle atomically verifies under o.liveMu -> ls.mu that sessionID is
// an idle live ephemeral session (no active/dispatching/queued turns, no exclusive busyOp,
// and no pending approvals), evicts it from o.live within the same critical section, closes
// its adapter handle cleanly, and transitions its persisted status to SessionStopped unless
// a concurrent caller already respawned the session. Returns true iff this call evicted and
// put the session to sleep.
func (o *Orchestrator) AutoSleepEphemeralIfIdle(ctx context.Context, sessionID string) bool {
	sid := strings.TrimSpace(sessionID)
	if sid == "" || o == nil {
		return false
	}

	o.liveMu.Lock()
	if o.busyOps[sid] != "" {
		o.liveMu.Unlock()
		return false
	}
	ls, ok := o.live[sid]
	if !ok || ls == nil || !ls.ephemeral {
		o.liveMu.Unlock()
		return false
	}
	ls.mu.Lock()
	busy := ls.activeTurn != nil || ls.dispatchingCount > 0 || len(ls.queuedTurns) > 0
	ls.mu.Unlock()
	if busy || o.hasPendingApproval(sid) {
		o.liveMu.Unlock()
		return false
	}
	delete(o.live, sid)
	o.liveMu.Unlock()

	o.clearSessionCommands(sid)
	if h := ls.getHandle(); h != nil {
		if rtp, ok := h.(adapter.ResumeTokenProvider); ok {
			harness := ls.harness
			if hk := h.Kind(); hk != "" {
				harness = hk
			}
			persistCtx := ctx
			if persistCtx == nil || persistCtx.Err() != nil {
				persistCtx = context.Background()
			}
			_ = o.persistResumeTokenForHarness(persistCtx, ls.projectID, sid, harness, rtp.ResumeToken())
		}
		_ = h.Close()
	}
	o.notifySessionClosed(sid)

	if o.store == nil {
		return true
	}
	writeCtx := ctx
	if writeCtx == nil || writeCtx.Err() != nil {
		var cancelFn context.CancelFunc
		writeCtx, cancelFn = context.WithTimeout(context.Background(), 3*time.Second)
		defer cancelFn()
	}

	// Do not overwrite status if a concurrent caller respawned sessionID after eviction.
	o.liveMu.RLock()
	_, respawned := o.live[sid]
	o.liveMu.RUnlock()
	if respawned {
		return true
	}

	sess, err := o.store.GetSession(writeCtx, sid)
	if err != nil || sess.Status == protocol.SessionStopped {
		return true
	}

	o.liveMu.RLock()
	_, respawned = o.live[sid]
	o.liveMu.RUnlock()
	if respawned {
		return true
	}

	sess.Status = protocol.SessionStopped
	sess.UnreadApprovals = 0
	if err := o.store.UpdateSession(writeCtx, sess); err == nil {
		if env, evErr := o.store.AppendEventPreservingUpdatedAt(writeCtx, sess.ID, "", protocol.EventSessionUpdated, sess); evErr == nil && o.hub != nil {
			o.hub.Publish(env)
		}
	}
	return true
}

func (o *Orchestrator) startTurnOnLive(
	ctx context.Context,
	ls *liveSession,
	params protocol.StartTurnParams,
	clientMsgID string,
	hopDepth int,
	preStagedPersisted []protocol.ContextAttachment,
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
	// concurrent exclusive lifecycle ops (set_harness, move_worktree).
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
		attachments: slices.Clone(params.Attachments),
		clientMsgID: strings.TrimSpace(clientMsgID),
		hopDepth:    hopDepth,
		startedAt:   time.Now(),
	}
	ls.activeTurn = ts
	ls.mu.Unlock()
	o.liveMu.Unlock()

	var (
		origAttachments   []protocol.ContextAttachment
		stagedAttachments []protocol.ContextAttachment
		stagedForHarness  bool
	)
	if len(preStagedPersisted) > 0 {
		origAttachments = slices.Clone(preStagedPersisted)
		stagedAttachments = office.StageTurnAttachments(ls.worktreePath, params.Attachments)
		stagedForHarness = !slices.Equal(stagedAttachments, origAttachments)
	} else {
		origAttachments, stagedAttachments, stagedForHarness = prepareTurnAttachments(ls.worktreePath, params.Attachments)
	}
	if len(origAttachments) > 0 {
		ls.mu.Lock()
		ts.attachments = origAttachments
		ls.mu.Unlock()
	}

	o.notifySessionTurnStarted(ls.projectID)

	if o.officeBackups != nil {
		o.officeBackups.SnapshotWorkspaceOfficeFiles(ls.worktreePath)
	}

	// Track A: Leading single `@<role> <task>` directly spawns and tracks the role's
	// target Harness/Model without waking or consuming the parent flagship model.
	if roleSlug, taskPrompt, ok := o.shouldUseDirectRoleDispatch(params.Prompt, origAttachments, ls.ephemeral, hopDepth); ok {
		return o.startDirectRoleTurnOnLive(ctx, ls, ts, params.Prompt, origAttachments, stagedAttachments, roleSlug, taskPrompt)
	}

	handle := ls.getHandle()
	if handle == nil {
		var attachErr error
		handle, attachErr = o.attachHandleToLive(ctx, ls)
		if attachErr != nil {
			o.releaseFailedTurnAndEvictLightweight(ls, turnID)
			return "", attachErr
		}
	}

	pendingHandoff := o.loadPendingHandoff(ctx, ls.projectID, sessionID)
	var (
		ambientXML    string
		commitAmbient func()
		memXML        string
		memDigest     string
	)
	// Anti-token-bloat & memory isolation: ephemeral leaf workers receive only explicit
	// scoped task prompts/attachments (and explicit pendingHandoff if queued), never
	// workspace peer preambles or full project memory dumps.
	if !ls.ephemeral {
		ambientXML, commitAmbient = o.prepareAmbientPreamble(ctx, sessionID, ls.projectID)
		memXML, memDigest = o.prepareProjectMemoriesPreamble(ctx, ls)
	}

	promptForHarness := params.Prompt
	attachmentsForHarness := slices.Clone(stagedAttachments)
	injected := stagedForHarness

	if hydratedAttachments, hydrated := o.hydrateSessionMentionAttachments(ctx, sessionID, ls.projectID, attachmentsForHarness); hydrated {
		attachmentsForHarness = hydratedAttachments
		injected = true
	}
	// Track B: Compound prompts mentioning `@role` hydrate compact <skein_mentioned_role>
	// delegation hints on the harness turn copy only (never on ephemeral leaf workers or
	// persisted timeline events).
	if !ls.ephemeral {
		if roleHydratedAtts, roleHydrated := o.hydrateRoleMentionAttachments(ctx, sessionID, ls.projectID, attachmentsForHarness); roleHydrated {
			attachmentsForHarness = roleHydratedAtts
			injected = true
		}
	}
	if pendingHandoff != "" {
		injected = true
		if strings.TrimSpace(params.Prompt) != "" {
			promptForHarness = pendingHandoff + "\n\n" + params.Prompt
		} else {
			promptForHarness = pendingHandoff
		}
	}
	if ambientXML != "" {
		injected = true
		peerAtt := protocol.ContextAttachment{
			Kind:    "peer_awareness",
			Content: ambientXML,
		}
		attachmentsForHarness = append([]protocol.ContextAttachment{peerAtt}, attachmentsForHarness...)
	}
	if memXML != "" {
		injected = true
		memAtt := protocol.ContextAttachment{
			Kind:    "memory",
			Content: memXML,
		}
		attachmentsForHarness = append([]protocol.ContextAttachment{memAtt}, attachmentsForHarness...)
	}
	if injected {
		ls.mu.Lock()
		ts.hasInjectedPreamble = true
		ls.mu.Unlock()
	}

	// Auto-name placeholder/greeting sessions from the user's prompt before dispatching to
	// the harness so concurrent upstream SessionInfoUpdate events cannot race or clobber
	// the localized auto-title.
	o.maybeAutoNameSessionFromPrompt(ctx, ls, params.Prompt, origAttachments)

	if err := handle.StartTurn(ctx, adapter.TurnRequest{
		TurnID:      turnID,
		Prompt:      promptForHarness,
		Attachments: attachmentsForHarness,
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
	if commitAmbient != nil {
		commitAmbient()
	}
	if memDigest != "" {
		ls.mu.Lock()
		ls.lastMemoryDigest = memDigest
		ls.mu.Unlock()
	}

	if err := o.ensureTurnStartedLogged(ctx, ls, ts); err != nil {
		o.abortUnloggedTurn(ls, ts, turnID)
		return "", err
	}
	return turnID, nil
}

func (o *Orchestrator) releaseFailedTurnAndEvictLightweight(ls *liveSession, turnID string) {
	if ls == nil {
		return
	}
	o.liveMu.Lock()
	ls.mu.Lock()
	if ls.activeTurn != nil && ls.activeTurn.turnID == turnID {
		ls.activeTurn = nil
	}
	if ls.handle == nil && ls.activeTurn == nil && ls.dispatchingCount == 0 && len(ls.queuedTurns) == 0 {
		if o.live[ls.sessionID] == ls {
			delete(o.live, ls.sessionID)
		}
	}
	ls.mu.Unlock()
	o.liveMu.Unlock()
}

func (o *Orchestrator) startDirectRoleTurnOnLive(
	ctx context.Context,
	ls *liveSession,
	ts *turnState,
	rawPrompt string,
	origAttachments []protocol.ContextAttachment,
	stagedAttachments []protocol.ContextAttachment,
	roleSlug string,
	taskPrompt string,
) (string, error) {
	dispatcher := o.getDirectRoleDispatcher()
	if dispatcher == nil {
		o.releaseFailedTurnAndEvictLightweight(ls, ts.turnID)
		return "", protocol.NewRPCError(protocol.CodeInternalError, protocol.ErrInternal, "direct role dispatcher is unavailable", nil)
	}

	dispatchCtx, dispatchCancel := context.WithCancel(o.bgCtx)
	ls.mu.Lock()
	ts.isDirectRole = true
	ts.directCancel = dispatchCancel
	ls.mu.Unlock()

	o.maybeAutoNameSessionFromPrompt(ctx, ls, rawPrompt, origAttachments)

	if err := o.ensureTurnStartedLogged(ctx, ls, ts); err != nil {
		dispatchCancel()
		o.abortUnloggedTurn(ls, ts, ts.turnID)
		o.releaseFailedTurnAndEvictLightweight(ls, ts.turnID)
		return "", err
	}

	nonRoleAtts := make([]protocol.ContextAttachment, 0, len(stagedAttachments))
	for _, att := range stagedAttachments {
		if strings.EqualFold(strings.TrimSpace(att.Kind), protocol.ContextAttachmentRole) {
			continue
		}
		nonRoleAtts = append(nonRoleAtts, att)
	}

	handle, dispatchErr := dispatcher.DispatchDirectRole(dispatchCtx, DirectRoleDispatchRequest{
		ParentSessionID: ls.sessionID,
		ProjectID:       ls.projectID,
		ParentTurnID:    ts.turnID,
		Role:            roleSlug,
		Prompt:          taskPrompt,
		Attachments:     nonRoleAtts,
	})
	if dispatchErr != nil {
		dispatchCancel()
		ls.mu.Lock()
		canceled := ts.directCancelRequested
		ls.mu.Unlock()

		writeCtx := ctx
		if writeCtx == nil || writeCtx.Err() != nil {
			var cancelFn context.CancelFunc
			writeCtx, cancelFn = context.WithTimeout(context.Background(), 3*time.Second)
			defer cancelFn()
		}

		stopReason := "error"
		if canceled {
			stopReason = "cancelled"
		} else {
			rpcErr, ok := toRPCError(dispatchErr).(*protocol.RPCError)
			if !ok || rpcErr == nil {
				rpcErr = protocol.NewRPCError(protocol.CodeInternalError, protocol.ErrInternal, dispatchErr.Error(), nil)
			}
			if errEnv, appErr := o.store.AppendEvent(writeCtx, ls.sessionID, ts.turnID, protocol.EventSessionError, protocol.SessionErrorPayload{
				Error:       *rpcErr,
				Recoverable: true,
			}); appErr == nil && o.hub != nil {
				o.hub.Publish(errEnv)
			}
		}

		o.completeDirectRoleTurn(writeCtx, ls, ts, stopReason, 0, "")
		return ts.turnID, nil
	}

	ls.mu.Lock()
	ts.directChildID = handle.ChildSessionID
	alreadyCanceled := ts.directCancelRequested
	ls.mu.Unlock()

	if alreadyCanceled {
		dispatchCancel()
		o.cancelDirectRoleChild(context.Background(), ls.sessionID, handle.ChildSessionID)
	}

	started := o.goBg(func() {
		defer dispatchCancel()
		var outcome DirectRoleDispatchOutcome
		if handle.Done != nil {
			select {
			case out, ok := <-handle.Done:
				if ok {
					outcome = out
				} else {
					outcome.StopReason = "cancelled"
				}
			case <-o.bgCtx.Done():
				outcome.StopReason = "cancelled"
			}
		}
		o.finishDirectRoleTurn(ls, ts, roleSlug, taskPrompt, outcome)
	})
	if !started {
		dispatchCancel()
		o.finishDirectRoleTurn(ls, ts, roleSlug, taskPrompt, DirectRoleDispatchOutcome{
			ChildSessionID: handle.ChildSessionID,
			Role:           roleSlug,
			StopReason:     "cancelled",
		})
	}
	return ts.turnID, nil
}

func (o *Orchestrator) cancelDirectRoleChild(ctx context.Context, parentSessionID, childSessionID string) {
	if o == nil {
		return
	}
	if ctx == nil || ctx.Err() != nil {
		ctx = context.Background()
	}
	o.CancelAndSleepEphemeralChildren(ctx, parentSessionID, "parent_cancelled", true)
	childID := strings.TrimSpace(childSessionID)
	if childID != "" && o.IsSessionRunning(childID) {
		cancelCtx, cancelFn := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		_ = o.CancelTurn(cancelCtx, childID, "")
		cancelFn()
	}
}

func (o *Orchestrator) finishDirectRoleTurn(
	ls *liveSession,
	ts *turnState,
	roleSlug string,
	taskPrompt string,
	outcome DirectRoleDispatchOutcome,
) {
	if o == nil || ls == nil || ts == nil {
		return
	}
	if o.isClosing() {
		o.releaseFailedTurnAndEvictLightweight(ls, ts.turnID)
		return
	}

	ls.mu.Lock()
	canceled := ts.directCancelRequested
	ls.mu.Unlock()

	stopReason := strings.ToLower(strings.TrimSpace(outcome.StopReason))
	if canceled {
		stopReason = "cancelled"
	} else {
		switch stopReason {
		case "cancelled", "error", "end_turn":
		default:
			stopReason = "end_turn"
		}
	}

	writeCtx, cancel := context.WithTimeout(o.bgCtx, 5*time.Second)
	defer cancel()

	if stopReason == "error" && !canceled && strings.TrimSpace(outcome.ErrorMessage) != "" {
		rpcErr := protocol.NewRPCError(protocol.CodeInternalError, protocol.ErrInternal, strings.TrimSpace(outcome.ErrorMessage), map[string]any{
			"role":             roleSlug,
			"child_session_id": outcome.ChildSessionID,
		})
		if errEnv, appErr := o.store.AppendEvent(writeCtx, ls.sessionID, ts.turnID, protocol.EventSessionError, protocol.SessionErrorPayload{
			Error:       *rpcErr,
			Recoverable: true,
		}); appErr == nil && o.hub != nil {
			o.hub.Publish(errEnv)
		}
	}

	if reply := strings.TrimSpace(outcome.FinalReply); reply != "" {
		if msgEnv, appErr := o.store.AppendEvent(writeCtx, ls.sessionID, ts.turnID, protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
			MessageID: "msg_" + ts.turnID,
			Role:      protocol.RoleAssistant,
			Content:   reply,
		}); appErr == nil && o.hub != nil {
			o.hub.Publish(msgEnv)
		}
	}

	handoffSummary := formatDirectRoleResultHandoff(roleSlug, taskPrompt, outcome, stopReason)
	o.completeDirectRoleTurn(writeCtx, ls, ts, stopReason, outcome.DurationMs, handoffSummary)
}

func (o *Orchestrator) completeDirectRoleTurn(
	ctx context.Context,
	ls *liveSession,
	ts *turnState,
	stopReason string,
	durationMs int64,
	handoffSummary string,
) {
	// Persist context flow-back BEFORE clearing activeTurn and publishing EventTurnCompleted
	// so any subsequent parent turn starting immediately on turn.completed sees it.
	if strings.TrimSpace(handoffSummary) != "" && o.store != nil {
		_ = o.appendPendingHandoff(ctx, ls.projectID, ls.sessionID, handoffSummary)
	}

	var (
		env     protocol.EventEnvelope
		haveEnv bool
	)
	effectiveDurationMs := durationMs
	if ts != nil && !ts.startedAt.IsZero() {
		if wallMs := time.Since(ts.startedAt).Milliseconds(); wallMs > effectiveDurationMs {
			effectiveDurationMs = wallMs
		}
	}
	if o.store != nil {
		if appended, appErr := o.store.AppendEvent(ctx, ls.sessionID, ts.turnID, protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
			TurnID:     ts.turnID,
			StopReason: stopReason,
			DurationMs: effectiveDurationMs,
			Harness:    ls.harness,
		}); appErr == nil {
			env = appended
			haveEnv = true
		}
	}

	var nextQueued *queuedTurn
	o.liveMu.Lock()
	ls.mu.Lock()
	if ls.activeTurn == ts {
		ls.activeTurn = nil
	}
	if len(ls.queuedTurns) > 0 && (stopReason != "cancelled" || ls.queuedTurns[0].interruptDispatch) {
		item := ls.queuedTurns[0]
		ls.queuedTurns = ls.queuedTurns[1:]
		ls.dispatchingCount++
		nextQueued = &item
	}
	if nextQueued == nil && ls.handle == nil && ls.activeTurn == nil && ls.dispatchingCount == 0 && len(ls.queuedTurns) == 0 {
		if o.live[ls.sessionID] == ls {
			delete(o.live, ls.sessionID)
		}
	}
	ls.mu.Unlock()
	o.liveMu.Unlock()

	o.clearConflictSteerForSession(ls.sessionID)
	if haveEnv && o.hub != nil {
		o.hub.Publish(env)
	}
	o.triggerBackgroundDiffRefresh(ls, ts.turnID)
	if nextQueued != nil {
		o.triggerQueuedTurnDispatch(ls, *nextQueued)
	}
}

const (
	maxDirectRoleResultHandoffBytes = 1400
	maxPendingHandoffMergedBytes    = 16384
)

func formatDirectRoleResultHandoff(
	roleSlug string,
	taskPrompt string,
	outcome DirectRoleDispatchOutcome,
	stopReason string,
) string {
	reply := strings.TrimSpace(outcome.FinalReply)
	if stopReason != "end_turn" && reply == "" && len(outcome.ChangedFiles) == 0 {
		return ""
	}
	attrs := []string{
		fmt.Sprintf("role=%q", sanitizeXMLAttr(roleSlug)),
	}
	if outcome.Harness != "" {
		attrs = append(attrs, fmt.Sprintf("harness=%q", sanitizeXMLAttr(string(outcome.Harness))))
	}
	if strings.TrimSpace(outcome.Model) != "" {
		attrs = append(attrs, fmt.Sprintf("model=%q", sanitizeXMLAttr(outcome.Model)))
	}
	attrs = append(attrs, fmt.Sprintf("status=%q", sanitizeXMLAttr(stopReason)))

	var b strings.Builder
	b.WriteString("<skein_direct_role_result ")
	b.WriteString(strings.Join(attrs, " "))
	b.WriteString(">\n")
	if req := compactHandoffText(taskPrompt, 240); req != "" {
		b.WriteString("<request>")
		b.WriteString(strings.ReplaceAll(req, "</skein_direct_role_result>", `<\/skein_direct_role_result>`))
		b.WriteString("</request>\n")
	}
	if reply != "" {
		compactReply := compactHandoffText(reply, 700)
		b.WriteString("<reply>")
		b.WriteString(strings.ReplaceAll(compactReply, "</skein_direct_role_result>", `<\/skein_direct_role_result>`))
		b.WriteString("</reply>\n")
	}
	if len(outcome.ChangedFiles) > 0 {
		files := outcome.ChangedFiles
		suffix := ""
		if len(files) > 12 {
			suffix = fmt.Sprintf(" (+%d more)", len(files)-12)
			files = files[:12]
		}
		b.WriteString("<changed_files>")
		b.WriteString(sanitizeHandoffText(strings.Join(files, ", ")) + suffix)
		b.WriteString("</changed_files>\n")
	}
	b.WriteString("</skein_direct_role_result>")
	out := b.String()
	if len(out) > maxDirectRoleResultHandoffBytes {
		const closing = "\n</skein_direct_role_result>"
		out = truncateUTF8Bytes(out, maxDirectRoleResultHandoffBytes-len(closing)) + closing
	}
	return out
}

func (o *Orchestrator) appendPendingHandoff(ctx context.Context, projectID, sessionID, addition string) error {
	addition = strings.TrimSpace(addition)
	if addition == "" {
		return nil
	}
	existing := o.loadPendingHandoff(ctx, projectID, sessionID)
	merged := addition
	if existing != "" {
		merged = existing + "\n\n" + addition
		if len(merged) > maxPendingHandoffMergedBytes {
			// Preserve the newest direct-role results within the byte cap.
			if len(addition) >= maxPendingHandoffMergedBytes {
				merged = truncateUTF8Bytes(addition, maxPendingHandoffMergedBytes)
			} else {
				budget := maxPendingHandoffMergedBytes - len(addition) - 2
				merged = truncateUTF8Bytes(existing, budget) + "\n\n" + addition
			}
		}
	}
	return o.queuePendingHandoff(ctx, projectID, sessionID, merged)
}

func (o *Orchestrator) prepareProjectMemoriesPreamble(ctx context.Context, ls *liveSession) (string, string) {
	if o == nil || o.store == nil || ls == nil || strings.TrimSpace(ls.projectID) == "" {
		return "", ""
	}
	entries, err := o.store.ListMemories(ctx, ls.projectID, "")
	if err != nil || len(entries) == 0 {
		return "", ""
	}
	xml, digest := buildProjectMemoriesXML(ls.projectID, entries, ls.sessionID)
	if xml == "" || digest == "" {
		return "", ""
	}
	ls.mu.Lock()
	unchanged := ls.lastMemoryDigest == digest
	ls.mu.Unlock()
	if unchanged {
		return "", ""
	}
	return xml, digest
}

func (o *Orchestrator) prepareAmbientPreamble(
	ctx context.Context,
	sessionID string,
	projectID string,
) (string, func()) {
	o.peerHooksMu.RLock()
	provider := o.peerAwareness
	o.peerHooksMu.RUnlock()
	if provider == nil {
		return "", nil
	}
	if prep, ok := provider.(peerAwarenessPreparer); ok {
		return prep.prepareAmbientPreamble(ctx, sessionID, projectID, 0)
	}
	return provider.BuildAmbientPreamble(ctx, sessionID, projectID, 0), nil
}

func (o *Orchestrator) hydrateRoleMentionAttachments(
	ctx context.Context,
	sessionID string,
	projectID string,
	attachments []protocol.ContextAttachment,
) ([]protocol.ContextAttachment, bool) {
	if len(attachments) == 0 {
		return attachments, false
	}
	o.peerHooksMu.RLock()
	resolver := o.roleMentionResolver
	o.peerHooksMu.RUnlock()
	if resolver == nil {
		return attachments, false
	}

	resolvedByRole := make(map[string]string)
	hydrated := slices.Clone(attachments)
	changed := false
	for i, att := range hydrated {
		if !strings.EqualFold(strings.TrimSpace(att.Kind), protocol.ContextAttachmentRole) {
			continue
		}
		slug := protocol.CanonicalRoleName(att.Path)
		if slug == "" {
			continue
		}
		xml, seen := resolvedByRole[slug]
		if !seen {
			xml = resolver.ResolveRoleMention(ctx, sessionID, projectID, slug)
			resolvedByRole[slug] = xml
		}
		if xml != "" {
			hydrated[i].Content = xml
			changed = true
		}
	}
	if !changed {
		return attachments, false
	}
	return hydrated, true
}

const (
	sessionMentionTotalTokenCap = 1200
	sessionMentionMinPerCap     = 250
	sessionMentionMaxPerCap     = 500
)

func (o *Orchestrator) hydrateSessionMentionAttachments(
	ctx context.Context,
	sessionID string,
	projectID string,
	attachments []protocol.ContextAttachment,
) ([]protocol.ContextAttachment, bool) {
	if len(attachments) == 0 {
		return attachments, false
	}
	o.peerHooksMu.RLock()
	resolver := o.sessionMentionResolver
	o.peerHooksMu.RUnlock()
	if resolver == nil {
		return attachments, false
	}

	mentionCount := 0
	distinctTargets := make(map[string]struct{})
	for _, att := range attachments {
		if strings.EqualFold(strings.TrimSpace(att.Kind), protocol.ContextAttachmentSession) {
			mentionCount++
			if tid := strings.TrimSpace(att.Path); tid != "" {
				distinctTargets[tid] = struct{}{}
			}
		}
	}
	if mentionCount == 0 {
		return attachments, false
	}

	divisor := len(distinctTargets)
	if divisor <= 0 {
		divisor = mentionCount
	}
	perCap := sessionMentionTotalTokenCap / divisor
	if perCap < sessionMentionMinPerCap {
		perCap = sessionMentionMinPerCap
	}
	if perCap > sessionMentionMaxPerCap {
		perCap = sessionMentionMaxPerCap
	}

	resolvedByTarget := make(map[string]string, len(distinctTargets))
	hydrated := slices.Clone(attachments)
	changed := false
	for i, att := range hydrated {
		if !strings.EqualFold(strings.TrimSpace(att.Kind), protocol.ContextAttachmentSession) {
			continue
		}
		targetID := strings.TrimSpace(att.Path)
		if targetID == "" {
			continue
		}
		xml, seen := resolvedByTarget[targetID]
		if !seen {
			xml = resolver.ResolveSessionMention(ctx, sessionID, projectID, targetID, perCap)
			resolvedByTarget[targetID] = xml
		}
		if xml != "" {
			hydrated[i].Content = xml
			changed = true
		}
	}
	if !changed {
		return attachments, false
	}
	return hydrated, true
}

// QueueTurn enqueues a follow-up prompt into the session's FIFO queue when a turn is active,
// or dispatches it immediately when the session is idle.
func (o *Orchestrator) QueueTurn(ctx context.Context, params protocol.QueueTurnParams) (protocol.QueueTurnResult, error) {
	return o.queueTurnWithHop(ctx, params, 0, true)
}

// QueuePeerTurn enqueues a follow-up prompt with the propagated peer hopDepth.
func (o *Orchestrator) QueuePeerTurn(ctx context.Context, params protocol.QueueTurnParams, hopDepth int) (protocol.QueueTurnResult, error) {
	if hopDepth < 0 {
		hopDepth = 0
	}
	return o.queueTurnWithHop(ctx, params, hopDepth, false)
}

func (o *Orchestrator) queueTurnWithHop(ctx context.Context, params protocol.QueueTurnParams, hopDepth int, autoReactivate bool) (protocol.QueueTurnResult, error) {
	if hopDepth < 0 {
		hopDepth = 0
	}
	sessionID := strings.TrimSpace(params.SessionID)
	if sessionID == "" {
		return protocol.QueueTurnResult{}, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "session_id is required", nil)
	}
	if strings.TrimSpace(params.Prompt) == "" && len(params.Attachments) == 0 {
		return protocol.QueueTurnResult{}, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "prompt or attachments must not be empty", nil)
	}

	ls, _, err := o.ensureSessionForTurn(ctx, sessionID, params.Prompt, params.Attachments, hopDepth, autoReactivate)
	if err != nil {
		return protocol.QueueTurnResult{}, err
	}

	queueID, err := randomPrefixedID("q_")
	if err != nil {
		return protocol.QueueTurnResult{}, err
	}

	persistedQueuedAtts, harnessQueuedAtts, _ := prepareTurnAttachments(ls.worktreePath, params.Attachments)

	enqueueLocked := func() (int, error) {
		item := queuedTurn{
			queueID:              queueID,
			prompt:               params.Prompt,
			attachments:          slices.Clone(harnessQueuedAtts),
			persistedAttachments: slices.Clone(persistedQueuedAtts),
			hopDepth:             hopDepth,
			createdAt:            time.Now().UTC(),
		}
		ls.queuedTurns = append(ls.queuedTurns, item)
		pos := len(ls.queuedTurns)
		ls.mu.Unlock()

		env, appErr := o.store.AppendEvent(ctx, sessionID, "", protocol.EventTurnQueued, protocol.TurnQueuedPayload{
			QueueID:     queueID,
			SessionID:   sessionID,
			Prompt:      item.prompt,
			Attachments: item.eventAttachments(),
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
		Attachments: harnessQueuedAtts,
	}, "", hopDepth, persistedQueuedAtts, nil); startErr != nil {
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

// QueuePeerTurnIfWorking atomically enqueues a peer-originated follow-up prompt ONLY when
// sessionID is actively working (has an active or dispatching turn and no pending user
// approval). Unlike QueuePeerTurn, it NEVER cold-starts or wakes a non-working session,
// returning ERR_PEER_TARGET_NOT_WORKING instead.
func (o *Orchestrator) QueuePeerTurnIfWorking(ctx context.Context, params protocol.QueueTurnParams, hopDepth int) (protocol.QueueTurnResult, error) {
	if hopDepth < 0 {
		hopDepth = 0
	}
	sessionID := strings.TrimSpace(params.SessionID)
	if sessionID == "" {
		return protocol.QueueTurnResult{}, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "session_id is required", nil)
	}
	if strings.TrimSpace(params.Prompt) == "" && len(params.Attachments) == 0 {
		return protocol.QueueTurnResult{}, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "prompt or attachments must not be empty", nil)
	}

	resolveStatus := func() protocol.SessionStatus {
		if o.hasPendingApproval(sessionID) {
			return protocol.SessionWaitingApproval
		}
		if o.store != nil {
			if sess, err := o.store.GetSession(ctx, sessionID); err == nil && sess.Status != "" && sess.Status != protocol.SessionRunning {
				return sess.Status
			}
		}
		return protocol.SessionIdle
	}

	ls, ok := o.getLiveSession(sessionID)
	if !ok || ls == nil {
		return protocol.QueueTurnResult{}, protocol.NewPeerTargetNotWorkingError(sessionID, resolveStatus())
	}

	queueID, err := randomPrefixedID("q_")
	if err != nil {
		return protocol.QueueTurnResult{}, err
	}

	persistedQueuedAtts, harnessQueuedAtts, _ := prepareTurnAttachments(ls.worktreePath, params.Attachments)

	ls.mu.Lock()
	if (ls.activeTurn == nil && ls.dispatchingCount == 0) || o.hasPendingApproval(sessionID) {
		ls.mu.Unlock()
		return protocol.QueueTurnResult{}, protocol.NewPeerTargetNotWorkingError(sessionID, resolveStatus())
	}
	item := queuedTurn{
		queueID:              queueID,
		prompt:               params.Prompt,
		attachments:          slices.Clone(harnessQueuedAtts),
		persistedAttachments: slices.Clone(persistedQueuedAtts),
		hopDepth:             hopDepth,
		createdAt:            time.Now().UTC(),
	}
	ls.queuedTurns = append(ls.queuedTurns, item)
	pos := len(ls.queuedTurns)
	ls.mu.Unlock()

	env, appErr := o.store.AppendEvent(ctx, sessionID, "", protocol.EventTurnQueued, protocol.TurnQueuedPayload{
		QueueID:     queueID,
		SessionID:   sessionID,
		Prompt:      item.prompt,
		Attachments: item.eventAttachments(),
		Action:      "queued",
		Position:    pos,
	})
	if appErr != nil {
		ls.mu.Lock()
		if idx := slices.IndexFunc(ls.queuedTurns, func(q queuedTurn) bool { return q.queueID == queueID }); idx >= 0 {
			ls.queuedTurns = slices.Delete(ls.queuedTurns, idx, idx+1)
		}
		ls.mu.Unlock()
		return protocol.QueueTurnResult{}, appErr
	}
	o.hub.Publish(env)
	return protocol.QueueTurnResult{
		QueueID:   queueID,
		SessionID: sessionID,
		Position:  pos,
	}, nil
}

// SendTurn atomically resolves the session's live turn state and delivers the user's message
// according to params.Delivery ("auto" | "steer" | "queue" | "interrupt"), eliminating client-side
// running/idle TOCTOU races and falling back cleanly when a turn ends or starts mid-flight.
func (o *Orchestrator) SendTurn(
	ctx context.Context,
	params protocol.SendTurnParams,
	clientMsgID string,
) (protocol.SendTurnResult, error) {
	sessionID := strings.TrimSpace(params.SessionID)
	if sessionID == "" {
		return protocol.SendTurnResult{}, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "session_id is required", nil)
	}
	if strings.TrimSpace(params.Prompt) == "" && len(params.Attachments) == 0 && len(params.Annotations) == 0 {
		return protocol.SendTurnResult{}, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "prompt, attachments, or annotations must not be empty", nil)
	}

	msgID := strings.TrimSpace(clientMsgID)
	if msgID == "" {
		msgID = strings.TrimSpace(params.ClientMsgID)
	}
	delivery := params.Delivery
	switch delivery {
	case "", protocol.SendDeliveryAuto:
		delivery = protocol.SendDeliveryAuto
	case protocol.SendDeliverySteer, protocol.SendDeliveryQueue, protocol.SendDeliveryInterrupt:
	default:
		return protocol.SendTurnResult{}, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			fmt.Sprintf("unsupported delivery mode %q", delivery),
			map[string]any{"delivery": string(delivery)},
		)
	}

	o.liveMu.RLock()
	if op := o.busyOps[sessionID]; op != "" {
		o.liveMu.RUnlock()
		return protocol.SendTurnResult{}, protocol.NewRPCError(
			protocol.CodeConflict,
			protocol.ErrSessionBusy,
			fmt.Sprintf("session is busy (%s in progress)", op),
			map[string]any{"session_id": sessionID, "operation": op},
		)
	}
	o.liveMu.RUnlock()

	directPrompt := params.Prompt
	if len(params.Annotations) > 0 {
		directPrompt = ""
	}
	ls, sess, err := o.ensureSessionForTurn(ctx, sessionID, directPrompt, params.Attachments, 0, true)
	if err != nil {
		return protocol.SendTurnResult{}, err
	}
	caps := sess.Capabilities
	if h := ls.getHandle(); h != nil {
		caps = h.Capabilities()
	}

	// Stage non-image data-URI uploads and persisted image paths once before start/steer/queue
	// dispatch so persisted events never bloat with raw base64, harness inputs retain full inline
	// image payloads, and steer/queue fallbacks never double-stage files into .skein/inbox/.
	persistedBaseAtts, harnessBaseAtts, _ := prepareTurnAttachments(ls.worktreePath, params.Attachments)

	// Prepare start/queue payload (formatting any inline annotations into prompt + attachments).
	fullPrompt := params.Prompt
	fullHarnessAtts := slices.Clone(harnessBaseAtts)
	fullPersistedAtts := slices.Clone(persistedBaseAtts)
	if len(params.Annotations) > 0 {
		fullPrompt = formatAnnotationsPrompt(params.Prompt, params.Annotations)
		for _, ann := range params.Annotations {
			diffAtt := protocol.ContextAttachment{
				Kind:      "diff_annotation",
				Path:      ann.FilePath,
				StartLine: ann.Line,
				EndLine:   ann.Line,
				Content:   ann.Comment,
			}
			fullHarnessAtts = append(fullHarnessAtts, diffAtt)
			fullPersistedAtts = append(fullPersistedAtts, diffAtt)
		}
	}

	enqueueAndMaybeInterrupt := func(front bool, interrupt bool) (protocol.SendTurnResult, bool, error) {
		queueID, idErr := randomPrefixedID("q_")
		if idErr != nil {
			return protocol.SendTurnResult{}, false, idErr
		}
		item := queuedTurn{
			queueID:              queueID,
			prompt:               fullPrompt,
			attachments:          slices.Clone(fullHarnessAtts),
			persistedAttachments: slices.Clone(fullPersistedAtts),
			clientMsgID:          msgID,
			interruptDispatch:    interrupt,
			createdAt:            time.Now().UTC(),
		}

		ls.mu.Lock()
		isBusy := ls.activeTurn != nil || ls.dispatchingCount > 0 || len(ls.queuedTurns) > 0
		if !isBusy {
			ls.mu.Unlock()
			return protocol.SendTurnResult{}, true, nil // retry as immediate start!
		}
		if front {
			ls.queuedTurns = append([]queuedTurn{item}, ls.queuedTurns...)
		} else {
			ls.queuedTurns = append(ls.queuedTurns, item)
		}
		pos := len(ls.queuedTurns)
		if front {
			pos = 1
		}
		ls.mu.Unlock()

		env, appErr := o.store.AppendEvent(ctx, sessionID, "", protocol.EventTurnQueued, protocol.TurnQueuedPayload{
			QueueID:     queueID,
			SessionID:   sessionID,
			Prompt:      item.prompt,
			Attachments: item.eventAttachments(),
			Action:      "queued",
			Position:    pos,
			ClientMsgID: msgID,
			Interrupt:   interrupt,
		})
		if appErr != nil {
			ls.mu.Lock()
			if idx := slices.IndexFunc(ls.queuedTurns, func(q queuedTurn) bool { return q.queueID == queueID }); idx >= 0 {
				ls.queuedTurns = slices.Delete(ls.queuedTurns, idx, idx+1)
			}
			ls.mu.Unlock()
			return protocol.SendTurnResult{}, false, appErr
		}
		o.hub.Publish(env)

		action := "queued"
		if interrupt {
			action = "interrupt_queued"
			o.triggerInterruptForQueuedItem(ls, queueID)
		}
		return protocol.SendTurnResult{
			SessionID:   sessionID,
			Action:      action,
			QueueID:     queueID,
			Position:    pos,
			ClientMsgID: msgID,
		}, false, nil
	}

	for attempt := 0; attempt < 3; attempt++ {
		ls.mu.Lock()
		isBusy := ls.activeTurn != nil || ls.dispatchingCount > 0 || len(ls.queuedTurns) > 0
		hasActiveTurn := ls.activeTurn != nil
		activeTurnID := ""
		activeIsDirect := false
		if ls.activeTurn != nil {
			activeTurnID = ls.activeTurn.turnID
			activeIsDirect = ls.activeTurn.isDirectRole
		}
		ls.mu.Unlock()
		canCancel := caps.SupportsCancel || activeIsDirect
		canSteer := caps.CanSteer && !activeIsDirect

		if !isBusy {
			turnID, startErr := o.startTurnOnLive(ctx, ls, protocol.StartTurnParams{
				SessionID:   sessionID,
				Prompt:      fullPrompt,
				Attachments: fullHarnessAtts,
			}, msgID, 0, fullPersistedAtts, nil)
			if startErr == nil {
				return protocol.SendTurnResult{
					SessionID:   sessionID,
					Action:      "started",
					TurnID:      turnID,
					ClientMsgID: msgID,
				}, nil
			}
			if isTurnStateConflictErr(startErr) {
				continue
			}
			return protocol.SendTurnResult{}, startErr
		}

		switch delivery {
		case protocol.SendDeliveryQueue:
			res, becameIdle, qErr := enqueueAndMaybeInterrupt(false, false)
			if becameIdle {
				continue
			}
			return res, qErr

		case protocol.SendDeliveryInterrupt:
			if canCancel {
				res, becameIdle, qErr := enqueueAndMaybeInterrupt(true, true)
				if becameIdle {
					continue
				}
				return res, qErr
			}
			res, becameIdle, qErr := enqueueAndMaybeInterrupt(false, false)
			if becameIdle {
				continue
			}
			return res, qErr

		case protocol.SendDeliverySteer, protocol.SendDeliveryAuto:
			if canSteer && hasActiveTurn {
				steerTurnID, steerErr := o.steerTurnWithHop(ctx, protocol.SteerTurnParams{
					SessionID:   sessionID,
					TurnID:      activeTurnID,
					Instruction: params.Prompt,
					Attachments: harnessBaseAtts,
					Annotations: params.Annotations,
				}, msgID, 0, persistedBaseAtts)
				if steerErr == nil {
					return protocol.SendTurnResult{
						SessionID:   sessionID,
						Action:      "steered",
						TurnID:      steerTurnID,
						ClientMsgID: msgID,
					}, nil
				}
				if !isSteerRecoverableErr(steerErr) {
					return protocol.SendTurnResult{}, steerErr
				}
				// Re-check live state: if turn ended during steer attempt, start immediately;
				// otherwise fall back to interrupt-and-send (explicit steer) or queue (auto).
				ls.mu.Lock()
				stillBusy := ls.activeTurn != nil || ls.dispatchingCount > 0 || len(ls.queuedTurns) > 0
				stillDirect := ls.activeTurn != nil && ls.activeTurn.isDirectRole
				ls.mu.Unlock()
				if !stillBusy {
					continue
				}
				if delivery == protocol.SendDeliverySteer && (caps.SupportsCancel || stillDirect) {
					res, becameIdle, qErr := enqueueAndMaybeInterrupt(true, true)
					if becameIdle {
						continue
					}
					return res, qErr
				}
				res, becameIdle, qErr := enqueueAndMaybeInterrupt(false, false)
				if becameIdle {
					continue
				}
				return res, qErr
			}

			if delivery == protocol.SendDeliverySteer && canCancel {
				res, becameIdle, qErr := enqueueAndMaybeInterrupt(true, true)
				if becameIdle {
					continue
				}
				return res, qErr
			}
			res, becameIdle, qErr := enqueueAndMaybeInterrupt(false, false)
			if becameIdle {
				continue
			}
			return res, qErr
		}
	}

	// Final fallback: enqueue cleanly so a valid send never fails due to repeated state flips.
	res, _, err := enqueueAndMaybeInterrupt(false, false)
	return res, err
}

// PromoteQueuedTurn atomically promotes a queued turn by queueID: starting it immediately if idle,
// steering the active turn if supported (and !params.Interrupt), or interrupting the active turn
// and dispatching it immediately next so queued prompts are never lost or duplicated.
func (o *Orchestrator) PromoteQueuedTurn(
	ctx context.Context,
	params protocol.PromoteQueuedTurnParams,
) (protocol.SendTurnResult, error) {
	sessionID := strings.TrimSpace(params.SessionID)
	queueID := strings.TrimSpace(params.QueueID)
	if sessionID == "" || queueID == "" {
		return protocol.SendTurnResult{}, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "session_id and queue_id are required", nil)
	}

	sess, err := o.store.GetSession(ctx, sessionID)
	if err != nil {
		return protocol.SendTurnResult{}, err
	}
	ls, ok := o.getLiveSession(sessionID)
	if !ok {
		return protocol.SendTurnResult{}, protocol.NewRPCError(
			protocol.CodeNotFound,
			protocol.ErrInvalidParams,
			"queued turn not found",
			map[string]any{"session_id": sessionID, "queue_id": queueID},
		)
	}
	caps := sess.Capabilities
	if h := ls.getHandle(); h != nil {
		caps = h.Capabilities()
	}

	ls.mu.Lock()
	idx := slices.IndexFunc(ls.queuedTurns, func(q queuedTurn) bool {
		return q.queueID == queueID
	})
	if idx < 0 {
		ls.mu.Unlock()
		return protocol.SendTurnResult{}, protocol.NewRPCError(
			protocol.CodeNotFound,
			protocol.ErrInvalidParams,
			"queued turn not found",
			map[string]any{"session_id": sessionID, "queue_id": queueID},
		)
	}
	item := ls.queuedTurns[idx]
	ls.queuedTurns = slices.Delete(ls.queuedTurns, idx, idx+1)
	isRunning := ls.activeTurn != nil || ls.dispatchingCount > 0
	hasActiveTurn := ls.activeTurn != nil
	activeTurnID := ""
	activeIsDirect := false
	if ls.activeTurn != nil {
		activeTurnID = ls.activeTurn.turnID
		activeIsDirect = ls.activeTurn.isDirectRole
	}
	ls.mu.Unlock()

	restoreToQueue := func(front bool, interrupt bool) error {
		item.interruptDispatch = interrupt
		ls.mu.Lock()
		if front {
			ls.queuedTurns = append([]queuedTurn{item}, ls.queuedTurns...)
		} else {
			if idx > len(ls.queuedTurns) {
				idx = len(ls.queuedTurns)
			}
			ls.queuedTurns = slices.Insert(ls.queuedTurns, idx, item)
		}
		pos := idx + 1
		if front {
			pos = 1
		}
		ls.mu.Unlock()

		env, appErr := o.store.AppendEvent(ctx, sessionID, "", protocol.EventTurnQueued, protocol.TurnQueuedPayload{
			QueueID:     item.queueID,
			SessionID:   sessionID,
			Prompt:      item.prompt,
			Attachments: item.eventAttachments(),
			Action:      "queued",
			Position:    pos,
			Interrupt:   interrupt,
		})
		if appErr == nil {
			o.hub.Publish(env)
		}
		return appErr
	}

	emitPromoted := func() {
		if env, appErr := o.store.AppendEvent(ctx, sessionID, "", protocol.EventTurnQueued, protocol.TurnQueuedPayload{
			QueueID:     item.queueID,
			SessionID:   sessionID,
			Prompt:      item.prompt,
			Attachments: item.eventAttachments(),
			Action:      "promoted",
			Position:    0,
		}); appErr == nil {
			o.hub.Publish(env)
		}
	}

	// Case 1: Session is idle -> start immediately.
	if !isRunning {
		turnID, startErr := o.startTurnOnLive(ctx, ls, protocol.StartTurnParams{
			SessionID:   sessionID,
			Prompt:      item.prompt,
			Attachments: item.attachments,
		}, "", item.hopDepth, item.persistedAttachments, nil)
		if startErr == nil {
			emitPromoted()
			return protocol.SendTurnResult{
				SessionID: sessionID,
				Action:    "started",
				TurnID:    turnID,
				QueueID:   item.queueID,
			}, nil
		}
		if !isTurnStateConflictErr(startErr) {
			_ = restoreToQueue(false, false)
			return protocol.SendTurnResult{}, startErr
		}
		// Turn became busy right as we promoted; fall through to running handling.
		ls.mu.Lock()
		hasActiveTurn = ls.activeTurn != nil
		activeIsDirect = ls.activeTurn != nil && ls.activeTurn.isDirectRole
		if ls.activeTurn != nil {
			activeTurnID = ls.activeTurn.turnID
		}
		ls.mu.Unlock()
	}

	// Case 2: Running + CanSteer + !Interrupt -> try mid-turn steer first.
	if !params.Interrupt && caps.CanSteer && !activeIsDirect && hasActiveTurn {
		steerTurnID, steerErr := o.steerTurnWithHop(ctx, protocol.SteerTurnParams{
			SessionID:   sessionID,
			TurnID:      activeTurnID,
			Instruction: item.prompt,
			Attachments: item.attachments,
		}, "", item.hopDepth, item.persistedAttachments)
		if steerErr == nil {
			emitPromoted()
			return protocol.SendTurnResult{
				SessionID: sessionID,
				Action:    "steered",
				TurnID:    steerTurnID,
				QueueID:   item.queueID,
			}, nil
		}
		if isSteerRecoverableErr(steerErr) {
			ls.mu.Lock()
			stillRunning := ls.activeTurn != nil || ls.dispatchingCount > 0
			ls.mu.Unlock()
			if !stillRunning {
				turnID, startErr := o.startTurnOnLive(ctx, ls, protocol.StartTurnParams{
					SessionID:   sessionID,
					Prompt:      item.prompt,
					Attachments: item.attachments,
				}, "", item.hopDepth, item.persistedAttachments, nil)
				if startErr == nil {
					emitPromoted()
					return protocol.SendTurnResult{
						SessionID: sessionID,
						Action:    "started",
						TurnID:    turnID,
						QueueID:   item.queueID,
					}, nil
				}
			}
			if !caps.SupportsCancel {
				_ = restoreToQueue(false, false)
				return protocol.SendTurnResult{}, steerErr
			}
		} else {
			_ = restoreToQueue(false, false)
			return protocol.SendTurnResult{}, steerErr
		}
	}

	// Case 3: Running + (!CanSteer || params.Interrupt || steer fell back) -> interrupt & dispatch next.
	if !caps.SupportsCancel && !activeIsDirect {
		_ = restoreToQueue(false, false)
		return protocol.SendTurnResult{}, protocol.NewRPCError(
			protocol.CodeCapabilityUnsupported,
			protocol.ErrCapabilityUnsupported,
			"session harness does not support mid-turn steering or cancellation",
			map[string]any{"session_id": sessionID, "harness": string(sess.Harness)},
		)
	}

	if err := restoreToQueue(true, true); err != nil {
		return protocol.SendTurnResult{}, err
	}
	o.triggerInterruptForQueuedItem(ls, item.queueID)
	return protocol.SendTurnResult{
		SessionID: sessionID,
		Action:    "interrupt_queued",
		QueueID:   item.queueID,
		Position:  1,
	}, nil
}

// triggerInterruptForQueuedItem cancels the active turn asynchronously and dispatches
// the queued interrupt item immediately if the active turn had already settled.
func (o *Orchestrator) triggerInterruptForQueuedItem(ls *liveSession, queueID string) {
	if ls == nil {
		return
	}
	o.goBg(func() {
		if o.bgCtx.Err() != nil {
			return
		}
		if o.approvals != nil {
			o.approvals.CancelSessionApprovals(ls.sessionID)
		}

		ls.mu.Lock()
		activeTurnID := ""
		isDirect := false
		var directCancel context.CancelFunc
		var directChildID string
		if ls.activeTurn != nil {
			activeTurnID = ls.activeTurn.turnID
			if ls.activeTurn.isDirectRole {
				isDirect = true
				ls.activeTurn.directCancelRequested = true
				directCancel = ls.activeTurn.directCancel
				directChildID = ls.activeTurn.directChildID
			}
		}
		hasActive := ls.activeTurn != nil || ls.dispatchingCount > 0
		h := ls.handle
		ls.mu.Unlock()

		if isDirect {
			if directCancel != nil {
				directCancel()
			}
			o.cancelDirectRoleChild(o.bgCtx, ls.sessionID, directChildID)
		} else if hasActive && h != nil {
			cancelCtx, cancel := context.WithTimeout(o.bgCtx, 4*time.Second)
			_ = h.CancelTurn(cancelCtx, activeTurnID)
			cancel()
		}

		// If the turn already completed before CancelTurn took effect (or completed without
		// triggering dispatch), immediately pop and dispatch this queued item.
		var immediate *queuedTurn
		ls.mu.Lock()
		if ls.activeTurn == nil && ls.dispatchingCount == 0 && len(ls.queuedTurns) > 0 && ls.queuedTurns[0].queueID == queueID {
			item := ls.queuedTurns[0]
			ls.queuedTurns = ls.queuedTurns[1:]
			ls.dispatchingCount++
			immediate = &item
		}
		ls.mu.Unlock()
		if immediate != nil {
			o.triggerQueuedTurnDispatch(ls, *immediate)
		}
	})
}

func isTurnStateConflictErr(err error) bool {
	var rpcErr *protocol.RPCError
	if !errors.As(err, &rpcErr) {
		return false
	}
	return rpcErr.ErrorCode == protocol.ErrSessionBusy || rpcErr.Code == protocol.CodeConflict
}

func isSteerRecoverableErr(err error) bool {
	var rpcErr *protocol.RPCError
	if !errors.As(err, &rpcErr) {
		return false
	}
	return rpcErr.Code == protocol.CodeConflict ||
		rpcErr.ErrorCode == protocol.ErrSessionBusy ||
		rpcErr.ErrorCode == protocol.ErrCapabilityUnsupported ||
		rpcErr.Code == protocol.CodeCapabilityUnsupported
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
		Attachments: removed.eventAttachments(),
		Action:      "dequeued",
		Position:    0,
	})
	if err != nil {
		return err
	}
	o.hub.Publish(env)
	return nil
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
	return o.steerTurnWithHop(ctx, params, clientMsgID, 0, nil)
}

// SteerPeerTurn injects a peer-originated mid-turn steer and raises the active turn's hopDepth
// to at least hopDepth so peer steer ping-pong stays bounded by max_hop_depth.
// Only actively working sessions (active turn, no pending user approval) may be steered;
// non-working targets fail with ERR_PEER_TARGET_NOT_WORKING.
func (o *Orchestrator) SteerPeerTurn(ctx context.Context, params protocol.SteerTurnParams, hopDepth int) (string, error) {
	if hopDepth < 0 {
		hopDepth = 0
	}
	sessionID := strings.TrimSpace(params.SessionID)
	if sessionID != "" && !o.IsSessionWorking(sessionID) {
		status := protocol.SessionIdle
		if o.hasPendingApproval(sessionID) {
			status = protocol.SessionWaitingApproval
		} else if o.store != nil {
			if sess, err := o.store.GetSession(ctx, sessionID); err == nil && sess.Status != "" && sess.Status != protocol.SessionRunning {
				status = sess.Status
			}
		}
		return "", protocol.NewPeerTargetNotWorkingError(sessionID, status)
	}
	return o.steerTurnWithHop(ctx, params, "", hopDepth, nil)
}

func (o *Orchestrator) steerTurnWithHop(
	ctx context.Context,
	params protocol.SteerTurnParams,
	clientMsgID string,
	minHopDepth int,
	preStagedPersisted []protocol.ContextAttachment,
) (string, error) {
	sessionID := strings.TrimSpace(params.SessionID)
	if sessionID == "" {
		return "", protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "session_id is required", nil)
	}
	if strings.TrimSpace(params.Instruction) == "" && len(params.Attachments) == 0 && len(params.Annotations) == 0 {
		return "", protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "instruction, attachments, or annotations must not be empty", nil)
	}

	sess, err := o.store.GetSession(ctx, sessionID)
	if err != nil {
		return "", err
	}
	ls, ok := o.getLiveSession(sessionID)
	canSteer := sess.Capabilities.CanSteer
	if ok && ls != nil {
		if h := ls.getHandle(); h != nil {
			canSteer = h.Capabilities().CanSteer
		}
	}
	if !canSteer {
		return "", protocol.NewRPCError(
			protocol.CodeCapabilityUnsupported,
			protocol.ErrCapabilityUnsupported,
			"session harness does not support mid-turn steering",
			map[string]any{"session_id": sessionID, "harness": string(sess.Harness)},
		)
	}

	if !ok {
		return "", protocol.NewRPCError(
			protocol.CodeConflict,
			protocol.ErrInvalidParams,
			"session has no active turn to steer",
			map[string]any{"session_id": sessionID},
		)
	}

	var (
		origAttachments   []protocol.ContextAttachment
		stagedAttachments []protocol.ContextAttachment
		stagedForHarness  bool
	)
	if len(preStagedPersisted) > 0 {
		origAttachments = slices.Clone(preStagedPersisted)
		stagedAttachments = office.StageTurnAttachments(ls.worktreePath, params.Attachments)
		stagedForHarness = !slices.Equal(stagedAttachments, origAttachments)
	} else {
		origAttachments, stagedAttachments, stagedForHarness = prepareTurnAttachments(ls.worktreePath, params.Attachments)
	}
	projectID := ls.projectID
	if projectID == "" {
		projectID = sess.ProjectID
	}
	attachmentsForHarness, hydratedAttachments := o.hydrateSessionMentionAttachments(ctx, sessionID, projectID, stagedAttachments)
	if !ls.ephemeral {
		if roleHydratedAtts, roleHydrated := o.hydrateRoleMentionAttachments(ctx, sessionID, projectID, attachmentsForHarness); roleHydrated {
			attachmentsForHarness = roleHydratedAtts
			hydratedAttachments = true
		}
	}
	hydratedAttachments = hydratedAttachments || stagedForHarness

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
	if ls.activeTurn.isDirectRole || ls.handle == nil {
		ls.mu.Unlock()
		return "", protocol.NewRPCError(
			protocol.CodeCapabilityUnsupported,
			protocol.ErrCapabilityUnsupported,
			"direct role turn does not support mid-turn steering",
			map[string]any{"session_id": sessionID},
		)
	}
	handle := ls.handle
	active := ls.activeTurn
	if minHopDepth > active.hopDepth {
		active.hopDepth = minHopDepth
	}
	turnID := strings.TrimSpace(params.TurnID)
	if turnID == "" {
		turnID = active.turnID
	}
	st := &steerState{
		turnID:                 turnID,
		instruction:            params.Instruction,
		attachments:            origAttachments,
		annotations:            slices.Clone(params.Annotations),
		clientMsgID:            strings.TrimSpace(clientMsgID),
		hasInjectedAttachments: hydratedAttachments,
	}
	ls.pendingSteers = append(ls.pendingSteers, st)
	ls.mu.Unlock()

	if err := handle.SteerTurn(ctx, adapter.SteerRequest{
		TurnID:      turnID,
		Instruction: params.Instruction,
		Attachments: slices.Clone(attachmentsForHarness),
		Annotations: slices.Clone(params.Annotations),
	}); err != nil {
		ls.mu.Lock()
		ls.removePendingSteerLocked(st)
		ls.mu.Unlock()
		return "", toRPCError(err)
	}

	if err := o.ensureTurnSteeredLogged(ctx, ls, st); err != nil {
		ls.mu.Lock()
		ls.removePendingSteerLocked(st)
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

	if h := ls.getHandle(); h != nil {
		cancelCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		cancelErr := h.CancelTurn(cancelCtx, turnID)
		cancel()
		if cancelErr != nil {
			o.liveMu.Lock()
			if cur, ok := o.live[ls.sessionID]; ok && cur == ls {
				delete(o.live, ls.sessionID)
			}
			o.liveMu.Unlock()
			_ = h.Close()
		}
	}

	ls.mu.Lock()
	if ls.activeTurn != nil && ((ts != nil && ls.activeTurn == ts) || (turnID != "" && ls.activeTurn.turnID == turnID)) {
		ls.activeTurn = nil
	}
	if len(ls.pendingSteers) > 0 {
		if turnID == "" {
			ls.pendingSteers = nil
		} else {
			ls.pendingSteers = slices.DeleteFunc(ls.pendingSteers, func(st *steerState) bool {
				return st == nil || st.turnID == "" || st.turnID == turnID
			})
		}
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

	ls, ok := o.getLiveSession(sessionID)
	var (
		isDirect        bool
		directCancel    context.CancelFunc
		directChildID   string
		handle          adapter.SessionHandle
		activeStartedAt time.Time
	)
	hasActiveTurn := false
	if ok && ls != nil {
		ls.mu.Lock()
		if ls.activeTurn != nil {
			hasActiveTurn = true
			activeStartedAt = ls.activeTurn.startedAt
			if turnID == "" {
				turnID = ls.activeTurn.turnID
			}
			if ls.activeTurn.isDirectRole {
				isDirect = true
				ls.activeTurn.directCancelRequested = true
				directCancel = ls.activeTurn.directCancel
				directChildID = ls.activeTurn.directChildID
			}
		}
		handle = ls.handle
		ls.mu.Unlock()
	}

	if !isDirect && !sess.Capabilities.SupportsCancel {
		return protocol.NewRPCError(
			protocol.CodeCapabilityUnsupported,
			protocol.ErrCapabilityUnsupported,
			"session harness does not support turn cancellation",
			map[string]any{"session_id": sessionID},
		)
	}

	o.approvals.CancelSessionApprovals(sessionID)
	if directCancel != nil {
		directCancel()
	}
	o.CancelAndSleepEphemeralChildren(ctx, sessionID, "parent_cancelled", true)

	if isDirect {
		if directChildID != "" && o.IsSessionRunning(directChildID) {
			_ = o.CancelTurn(ctx, directChildID, "")
		}
		return nil
	}

	recoverStaleRunningStatus := func() {
		curSess, getErr := o.store.GetSession(ctx, sessionID)
		if getErr != nil {
			return
		}
		if curSess.Status == protocol.SessionRunning || curSess.Status == protocol.SessionWaitingApproval || curSess.UnreadApprovals > 0 {
			curSess.Status = protocol.SessionIdle
			curSess.UnreadApprovals = 0
			curSess.UpdatedAt = time.Now().UTC()
			if updErr := o.store.UpdateSession(ctx, curSess); updErr == nil {
				if env, evErr := o.store.AppendEvent(ctx, curSess.ID, "", protocol.EventSessionUpdated, curSess); evErr == nil {
					o.hub.Publish(env)
				}
			}
		}
	}

	if !ok || handle == nil {
		o.clearLiveBackgroundState(sessionID)
		recoverStaleRunningStatus()
		return nil
	}

	if err := handle.CancelTurn(ctx, turnID); err != nil {
		if hasActiveTurn {
			// Upstream refused or timed out on turn cancel: force-evict the wedged handle
			// so the session does not stay permanently trapped in running state.
			_ = o.closeLiveSession(sessionID, false)
			cancelDurMs := int64(0)
			if !activeStartedAt.IsZero() {
				cancelDurMs = max(int64(0), time.Since(activeStartedAt).Milliseconds())
			}
			if env, evErr := o.store.AppendEvent(ctx, sessionID, turnID, protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
				TurnID:     turnID,
				StopReason: "cancelled",
				DurationMs: cancelDurMs,
				Harness:    sess.Harness,
				Model:      sess.Model,
			}); evErr == nil {
				o.hub.Publish(env)
			}
			recoverStaleRunningStatus()
			return nil
		}
		return toRPCError(err)
	}
	if !hasActiveTurn {
		o.clearLiveBackgroundState(sessionID)
		recoverStaleRunningStatus()
	}
	return nil
}

func mergeLiveBackgroundLocked(ls *liveSession) (int, int, []protocol.BackgroundActivity) {
	if ls == nil {
		return 0, 0, nil
	}
	var merged []protocol.BackgroundActivity
	if len(ls.backgroundActivities) > 0 || len(ls.daemonBgActivities) > 0 {
		combined := make([]protocol.BackgroundActivity, 0, len(ls.backgroundActivities)+len(ls.daemonBgActivities))
		combined = append(combined, ls.backgroundActivities...)
		combined = append(combined, ls.daemonBgActivities...)
		merged = protocol.NormalizeBackgroundActivities(combined)
	}
	aSub, aTool := protocol.SummarizeBackgroundActivities(ls.backgroundActivities)
	extraSub := max(0, ls.backgroundSubagents-aSub)
	extraTool := max(0, ls.backgroundTools-aTool)
	mSub, mTool := protocol.SummarizeBackgroundActivities(merged)
	return mSub + extraSub, mTool + extraTool, merged
}

// SetDaemonBackgroundActivities updates daemon-owned background waits (such as
// armed peer.watch entries and cross-harness subagent watchers) for sessionID
// and publishes an ephemeral SessionBackgroundUpdated event when the merged state changes.
func (o *Orchestrator) SetDaemonBackgroundActivities(sessionID string, items []protocol.BackgroundActivity) {
	sid := strings.TrimSpace(sessionID)
	if o == nil || sid == "" {
		return
	}
	ls, ok := o.getLiveSession(sid)
	if !ok || ls == nil {
		return
	}
	norm := protocol.NormalizeBackgroundActivities(items)
	ls.mu.Lock()
	prevSub, prevTool, prevItems := mergeLiveBackgroundLocked(ls)
	ls.daemonBgActivities = norm
	nextSub, nextTool, nextItems := mergeLiveBackgroundLocked(ls)
	changed := prevSub != nextSub || prevTool != nextTool || !protocol.EqualBackgroundActivities(prevItems, nextItems)
	ls.mu.Unlock()
	if changed {
		o.publishBackgroundState(sid, nextSub, nextTool, nextItems)
	}
}

// EnrichSession populates runtime-only live background watch state onto sess
// from the orchestrator's in-memory session handle state (never persisted to SQLite).
func (o *Orchestrator) EnrichSession(sess *protocol.Session) {
	if o == nil || sess == nil {
		return
	}
	ls, ok := o.getLiveSession(strings.TrimSpace(sess.ID))
	if !ok || ls == nil {
		sess.BackgroundSubagents = 0
		sess.BackgroundTools = 0
		sess.BackgroundActivities = nil
		return
	}
	ls.mu.Lock()
	subagents, tools, items := mergeLiveBackgroundLocked(ls)
	ls.mu.Unlock()
	sess.BackgroundSubagents = subagents
	sess.BackgroundTools = tools
	sess.BackgroundActivities = items
}

// EnrichSessions populates runtime-only live background watch state onto each session.
func (o *Orchestrator) EnrichSessions(sessions []protocol.Session) {
	for i := range sessions {
		o.EnrichSession(&sessions[i])
	}
}

// EnrichSessionDigest populates runtime-only live background watch state onto digest.
func (o *Orchestrator) EnrichSessionDigest(digest *protocol.SessionDigest) {
	if o == nil || digest == nil {
		return
	}
	ls, ok := o.getLiveSession(strings.TrimSpace(digest.SessionID))
	if !ok || ls == nil {
		digest.BackgroundSubagents = 0
		digest.BackgroundTools = 0
		digest.BackgroundActivities = nil
		return
	}
	ls.mu.Lock()
	subagents, tools, items := mergeLiveBackgroundLocked(ls)
	ls.mu.Unlock()
	digest.BackgroundSubagents = subagents
	digest.BackgroundTools = tools
	digest.BackgroundActivities = items
}

func (o *Orchestrator) publishBackgroundState(sessionID string, subagents, tools int, items []protocol.BackgroundActivity) {
	if o == nil || o.hub == nil || strings.TrimSpace(sessionID) == "" {
		return
	}
	payload := protocol.SessionBackgroundPayload{
		BackgroundSubagents:  max(0, subagents),
		BackgroundTools:      max(0, tools),
		BackgroundActivities: protocol.NormalizeBackgroundActivities(items),
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return
	}
	o.hub.Publish(protocol.EventEnvelope{
		Seq:       0,
		SessionID: sessionID,
		Timestamp: time.Now().UTC(),
		Type:      protocol.EventSessionBackgroundUpdated,
		Payload:   raw,
	})
}

func (o *Orchestrator) clearLiveBackgroundState(sessionID string) {
	ls, ok := o.getLiveSession(strings.TrimSpace(sessionID))
	if !ok || ls == nil {
		return
	}
	ls.mu.Lock()
	prevSub, prevTool, prevItems := mergeLiveBackgroundLocked(ls)
	had := prevSub > 0 || prevTool > 0 || len(prevItems) > 0
	ls.backgroundSubagents = 0
	ls.backgroundTools = 0
	ls.backgroundActivities = nil
	nextSub, nextTool, nextItems := mergeLiveBackgroundLocked(ls)
	ls.mu.Unlock()
	if had && (prevSub != nextSub || prevTool != nextTool || !protocol.EqualBackgroundActivities(prevItems, nextItems)) {
		o.publishBackgroundState(sessionID, nextSub, nextTool, nextItems)
	}
}

// SubmitAnnotations delivers inline Diff review annotations to sessionID: steering the
// active turn if running & CanSteer, queueing when running & non-steerable (or if steering
// fails), or starting a new turn otherwise (returning "steered" | "started" | "queued").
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

	queueFallback := func() (string, string, error) {
		qRes, qErr := o.QueueTurn(ctx, protocol.QueueTurnParams{
			SessionID:   sessionID,
			Prompt:      formatted,
			Attachments: attachments,
		})
		if qErr != nil {
			return "", "", qErr
		}
		if qRes.Position == 0 {
			return qRes.QueueID, "started", nil
		}
		return qRes.QueueID, "queued", nil
	}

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
	if running {
		return queueFallback()
	}

	tID, startErr := o.StartTurn(ctx, protocol.StartTurnParams{
		SessionID:   sessionID,
		Prompt:      formatted,
		Attachments: attachments,
	}, clientMsgID)
	if startErr != nil {
		var rpcErr *protocol.RPCError
		if errors.As(startErr, &rpcErr) && rpcErr.ErrorCode == protocol.ErrSessionBusy {
			return queueFallback()
		}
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
	var liveHandle adapter.SessionHandle
	if isLive {
		liveHandle = ls.getHandle()
	}

	if modelID != "" && (modelID != sess.Model || effort == "") {
		if !sess.Capabilities.SupportsModelSwitch {
			return protocol.Session{}, protocol.NewRPCError(
				protocol.CodeCapabilityUnsupported,
				protocol.ErrCapabilityUnsupported,
				"session harness does not support dynamic model switching",
				map[string]any{"session_id": sessionID, "harness": string(sess.Harness)},
			)
		}
		if liveHandle != nil {
			if err := liveHandle.SetModel(ctx, modelID); err != nil {
				return protocol.Session{}, toRPCError(err)
			}
			sess.Capabilities = liveHandle.Capabilities()
		}
		sess.Model = modelID
	}

	if effort != "" {
		if liveHandle != nil {
			if setter, ok := liveHandle.(adapter.ReasoningEffortSetter); ok {
				if err := setter.SetReasoningEffort(ctx, effort); err != nil {
					return protocol.Session{}, toRPCError(err)
				}
			}
		}
		sess.ReasoningEffort = effort
	}

	if sess.Status == protocol.SessionError {
		// Switching model/effort after a recoverable error (e.g. quota exhaustion) resets
		// the session cleanly to idle so clients clear the error card and allow continuing.
		sess.Status = protocol.SessionIdle
		sess.UnreadApprovals = 0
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
		if h := ls.getHandle(); h != nil {
			if err := h.SetAccessMode(ctx, mode); err != nil {
				return protocol.Session{}, toRPCError(err)
			}
			sess.Capabilities = h.Capabilities()
		}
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
	_ = o.persistSessionTitleUserLocked(ctx, sess.ProjectID, sess.ID)
	if ls, ok := o.getLiveSession(sess.ID); ok && ls != nil {
		ls.mu.Lock()
		ls.titleUserLocked = true
		ls.mu.Unlock()
	}
	if env, err := o.store.AppendEvent(ctx, sess.ID, "", protocol.EventSessionUpdated, sess); err == nil {
		sess.LastSeq = env.Seq
		o.hub.Publish(env)
	}
	return sess, nil
}

// ArchiveSession marks sessionID archived or unarchived, closes any live harness subprocess
// and normalizes active/approval status when archiving, and appends + broadcasts
// EventSessionUpdated so all connected clients converge immediately.
func (o *Orchestrator) ArchiveSession(ctx context.Context, sessionID string, archived bool) (protocol.Session, error) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return protocol.Session{}, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "session_id is required", nil)
	}
	if _, err := o.store.GetSession(ctx, sessionID); err != nil {
		return protocol.Session{}, err
	}
	if archived {
		o.CancelAndSleepEphemeralChildren(ctx, sessionID, "parent_archived", true)
		_ = o.closeLiveSession(sessionID, false)
	}
	if err := o.store.ArchiveSession(ctx, sessionID, archived); err != nil {
		return protocol.Session{}, err
	}
	sess, err := o.store.GetSession(ctx, sessionID)
	if err != nil {
		return protocol.Session{}, err
	}
	if archived && (sess.Status == protocol.SessionRunning || sess.Status == protocol.SessionWaitingApproval || sess.UnreadApprovals > 0) {
		sess.Status = protocol.SessionStopped
		sess.UnreadApprovals = 0
		if err := o.store.UpdateSession(ctx, sess); err != nil {
			return protocol.Session{}, err
		}
	}
	sess.Archived = archived
	if archived {
		sess.Pinned = false
	}
	if env, err := o.store.AppendEvent(ctx, sess.ID, "", protocol.EventSessionUpdated, sess); err == nil {
		sess.LastSeq = env.Seq
		if o.hub != nil {
			o.hub.Publish(env)
		}
	}
	return sess, nil
}

// SleepSession stops the active harness subprocess and pending approvals for sessionID
// while preserving its transcript and resume token, transitioning status to SessionStopped.
func (o *Orchestrator) SleepSession(ctx context.Context, sessionID string) (protocol.Session, error) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return protocol.Session{}, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "session_id is required", nil)
	}
	sess, err := o.store.GetSession(ctx, sessionID)
	if err != nil {
		return protocol.Session{}, err
	}
	o.CancelAndSleepEphemeralChildren(ctx, sessionID, "parent_slept", true)
	_ = o.closeLiveSession(sessionID, false)

	sess, err = o.store.GetSession(ctx, sessionID)
	if err != nil {
		return protocol.Session{}, err
	}
	sess.Status = protocol.SessionStopped
	sess.UnreadApprovals = 0
	if err := o.store.UpdateSession(ctx, sess); err != nil {
		return protocol.Session{}, err
	}
	if env, err := o.store.AppendEventPreservingUpdatedAt(ctx, sess.ID, "", protocol.EventSessionUpdated, sess); err == nil {
		sess.LastSeq = env.Seq
		o.hub.Publish(env)
	}
	return sess, nil
}

// SetSessionState persists per-session unread/muted/pinned flags and broadcasts EventSessionUpdated
// without bumping updated_at_ms so sidebar Updated sorting remains stable across restarts.
func (o *Orchestrator) SetSessionState(ctx context.Context, params protocol.SetSessionStateParams) (protocol.Session, error) {
	sessionID := strings.TrimSpace(params.SessionID)
	if sessionID == "" {
		return protocol.Session{}, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "session_id is required", nil)
	}
	sess, err := o.store.UpdateSessionPrefs(ctx, sessionID, params.Unread, params.Muted, params.Pinned)
	if err != nil {
		return protocol.Session{}, err
	}
	if env, err := o.store.AppendEventPreservingUpdatedAt(ctx, sess.ID, "", protocol.EventSessionUpdated, sess); err == nil {
		sess.LastSeq = env.Seq
		o.hub.Publish(env)
	}
	return sess, nil
}

// DeleteSession closes any active harness subprocess, permanently deletes sessionID
// from SQLite, and broadcasts EventSessionDeleted to connected clients.
func (o *Orchestrator) DeleteSession(ctx context.Context, sessionID string) error {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "session_id is required", nil)
	}
	if _, err := o.store.GetSession(ctx, sessionID); err != nil {
		return err
	}
	o.CancelAndSleepEphemeralChildren(ctx, sessionID, "parent_deleted", false)
	_ = o.closeLiveSession(sessionID, false)
	if err := o.store.DeleteSession(ctx, sessionID); err != nil {
		return err
	}
	if env, err := protocol.NewEventEnvelope(0, 0, sessionID, "", time.Now().UTC(), protocol.EventSessionDeleted, protocol.SessionDeletedPayload{
		SessionID: sessionID,
	}); err == nil && env != nil {
		o.hub.Publish(*env)
	}
	return nil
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
	if oldLive, isLive := o.getLiveSession(sess.ID); isLive {
		if h := oldLive.getHandle(); h != nil {
			if rtp, ok := h.(adapter.ResumeTokenProvider); ok {
				oldToken = strings.TrimSpace(rtp.ResumeToken())
			}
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

	// Cancel any lingering approvals and close old live handle cleanly before spawning target harness.
	o.approvals.CancelSessionApprovals(sess.ID)
	_ = o.closeLiveSession(sess.ID, false)

	ls := &liveSession{
		sessionID:       sess.ID,
		projectID:       sess.ProjectID,
		parentSessionID: strings.TrimSpace(sess.ParentSessionID),
		role:            protocol.NormalizeRoleName(sess.Role),
		ephemeral:       sess.Ephemeral,
		worktreeID:      wtID,
		worktreePath:    wtPath,
		harness:         params.Harness,
		toolKinds:       make(map[string]string),
	}
	sink := &sessionEventSink{
		orch: o,
		ls:   ls,
	}

	effectiveEffort := targetEffort
	if effectiveEffort == "" {
		effectiveEffort = sess.ReasoningEffort
	}

	var (
		newHandle         adapter.SessionHandle
		usedFallbackFresh bool
	)
	if targetResumeToken != "" {
		newHandle, err = drv.StartSession(ctx, o.buildSessionConfig(
			sess.ID,
			sess.ProjectID,
			targetResumeToken,
			wtPath,
			params.Harness,
			targetModel,
			effectiveEffort,
			sess.AccessMode,
			sink,
		))
		if err != nil || newHandle == nil {
			// Fall back to a fresh session + full context handoff if upstream rejects a stale resume token.
			usedFallbackFresh = true
			targetResumeToken = ""
			newHandle, err = drv.StartSession(ctx, o.buildSessionConfig(
				sess.ID,
				sess.ProjectID,
				"",
				wtPath,
				params.Harness,
				targetModel,
				effectiveEffort,
				sess.AccessMode,
				sink,
			))
		}
	} else {
		newHandle, err = drv.StartSession(ctx, o.buildSessionConfig(
			sess.ID,
			sess.ProjectID,
			"",
			wtPath,
			params.Harness,
			targetModel,
			effectiveEffort,
			sess.AccessMode,
			sink,
		))
	}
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
	if usedFallbackFresh && mode != HandoffModeFull {
		if fullPacket, fullErr := BuildContextHandoff(ctx, o.store, HandoffBuildOptions{
			SourceSessionID: sess.ID,
			SourceHarness:   oldHarness,
			TargetHarness:   params.Harness,
			Mode:            HandoffModeFull,
		}); fullErr == nil {
			packet = fullPacket
		}
	}

	ls.handle = newHandle
	sess.Harness = params.Harness
	if targetModel == "" {
		targetModel = resolveHandleActiveModel(newHandle)
	}
	sess.Model = targetModel
	sess.ReasoningEffort = effectiveEffort
	sess.Capabilities = newHandle.Capabilities()
	// Always reset status & transient turn indicators to idle on the fresh target handle so
	// clients clear any stale SessionError (e.g. model_usage_exhausted) or wedged SessionRunning.
	sess.Status = protocol.SessionIdle
	sess.UnreadApprovals = 0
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

	o.attachModelCatalogObserver(params.Harness, newHandle)
	o.attachQuotaLiveObserver(params.Harness, newHandle)
	o.attachCommandObserver(sess.ID, newHandle)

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
	if !proj.IsGit() {
		op := "session.move_worktree"
		if params.CreateWorktree {
			op = "worktree.create"
		}
		return protocol.Session{}, gitRequiredRPCError(op, proj.ID)
	}

	var (
		targetWT          string
		targetWtPath      string
		targetWTInfo      protocol.WorktreeInfo
		createdAutoWT     *protocol.WorktreeInfo
		autoBranchCreated bool
	)
	defer func() {
		if retErr != nil && createdAutoWT != nil {
			o.rollbackAutoWorktree(proj.RootPath, createdAutoWT, autoBranchCreated)
		}
	}()
	if params.CreateWorktree {
		if !proj.IsGit() {
			return protocol.Session{}, gitRequiredRPCError("worktree.create", proj.ID)
		}
		wt, createdBranch, wtErr := o.createAutoWorktree(ctx, proj, params.Branch, params.BaseBranch, false)
		if wtErr != nil {
			return protocol.Session{}, wtErr
		}
		createdAutoWT = &wt
		autoBranchCreated = createdBranch
		targetWTInfo = wt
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
		targetWTInfo = wt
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
	if curLive, isLive := o.getLiveSession(sess.ID); isLive {
		if h := curLive.getHandle(); h != nil {
			if rtp, ok := h.(adapter.ResumeTokenProvider); ok {
				curToken = strings.TrimSpace(rtp.ResumeToken())
			}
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

	_ = o.closeLiveSession(sess.ID, false)

	ls := &liveSession{
		sessionID:       sess.ID,
		projectID:       sess.ProjectID,
		parentSessionID: strings.TrimSpace(sess.ParentSessionID),
		role:            protocol.NormalizeRoleName(sess.Role),
		ephemeral:       sess.Ephemeral,
		worktreeID:      targetWT,
		worktreePath:    targetWtPath,
		harness:         sess.Harness,
		toolKinds:       make(map[string]string),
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
		newHandle, startErr = drv.StartSession(ctx, o.buildSessionConfig(
			sess.ID,
			sess.ProjectID,
			curToken,
			targetWtPath,
			sess.Harness,
			sess.Model,
			sess.ReasoningEffort,
			sess.AccessMode,
			sink,
		))
	}
	if newHandle == nil {
		usedFallbackFresh = true
		newHandle, startErr = drv.StartSession(ctx, o.buildSessionConfig(
			sess.ID,
			sess.ProjectID,
			"",
			targetWtPath,
			sess.Harness,
			sess.Model,
			sess.ReasoningEffort,
			sess.AccessMode,
			sink,
		))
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

	now := time.Now().UTC()
	branch := strings.TrimSpace(targetWTInfo.Branch)
	if branch == "" {
		branch = strings.TrimSpace(proj.DefaultBranch)
	}
	ls.handle = newHandle
	sess.WorktreeID = targetWT
	sess.Capabilities = newHandle.Capabilities()
	if sess.Model == "" {
		if resolved := resolveHandleActiveModel(newHandle); resolved != "" {
			sess.Model = resolved
		}
	}
	sess.SourceContext = &protocol.SessionSourceContext{
		RepoRoot:     proj.RootPath,
		WorktreePath: targetWtPath,
		Branch:       branch,
		HeadSHA:      strings.TrimSpace(targetWTInfo.HeadCommit),
		CapturedAt:   now,
	}
	sess.UpdatedAt = now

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

	o.attachModelCatalogObserver(sess.Harness, newHandle)
	o.attachQuotaLiveObserver(sess.Harness, newHandle)
	o.clearSessionCommands(sess.ID)
	o.attachCommandObserver(sess.ID, newHandle)

	if env, evErr := o.store.AppendEvent(ctx, sess.ID, "", protocol.EventSessionUpdated, sess); evErr == nil {
		sess.LastSeq = env.Seq
		o.hub.Publish(env)
	}
	return sess, nil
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

// CloseSession terminates a live SessionHandle (if running), cascades teardown to
// active ephemeral children, and cancels pending approvals.
func (o *Orchestrator) CloseSession(sessionID string) error {
	return o.closeLiveSession(sessionID, true)
}

func (o *Orchestrator) closeLiveSession(sessionID string, cascadeEphemeral bool) error {
	sessionID = strings.TrimSpace(sessionID)
	if cascadeEphemeral && sessionID != "" {
		o.CancelAndSleepEphemeralChildren(context.Background(), sessionID, "parent_closed", true)
	}
	o.clearSessionCommands(sessionID)
	if o.approvals != nil {
		o.approvals.CancelSessionApprovals(sessionID)
	}

	o.liveMu.Lock()
	ls, ok := o.live[sessionID]
	if ok {
		delete(o.live, sessionID)
	}
	o.liveMu.Unlock()

	var (
		closeErr      error
		directCancel  context.CancelFunc
		directChildID string
		handle        adapter.SessionHandle
	)
	if ok && ls != nil {
		ls.mu.Lock()
		prevSub, prevTool, prevItems := mergeLiveBackgroundLocked(ls)
		hadBg := prevSub > 0 || prevTool > 0 || len(prevItems) > 0
		ls.backgroundSubagents = 0
		ls.backgroundTools = 0
		ls.backgroundActivities = nil
		ls.daemonBgActivities = nil
		if ls.activeTurn != nil && ls.activeTurn.isDirectRole {
			ls.activeTurn.directCancelRequested = true
			directCancel = ls.activeTurn.directCancel
			directChildID = ls.activeTurn.directChildID
		}
		handle = ls.handle
		ls.mu.Unlock()
		if hadBg {
			o.publishBackgroundState(sessionID, 0, 0, nil)
		}
	}
	if directCancel != nil {
		directCancel()
	}
	if directChildID != "" && o.IsSessionRunning(directChildID) {
		cancelCtx, cancelFn := context.WithTimeout(context.Background(), 2*time.Second)
		_ = o.CancelTurn(cancelCtx, directChildID, "")
		cancelFn()
	}
	if handle != nil {
		closeErr = handle.Close()
	}
	o.notifySessionClosed(sessionID)
	return closeErr
}

// CloseActiveEphemeralChildren cancels and sleeps all active live ephemeral child
// sessions spawned by parentSessionID, emitting terminal failed WorkLogEntries onto parent.
func (o *Orchestrator) CloseActiveEphemeralChildren(parentSessionID string) {
	o.CancelAndSleepEphemeralChildren(context.Background(), parentSessionID, "parent_closed", true)
}

// CancelAndSleepEphemeralChildren cancels any active turn, sleeps (terminating subprocess
// handles cleanly), and finalizes parent WorkLogEntries for every live ephemeral child
// belonging to parentSessionID. Strict lock order: snapshots child IDs under o.liveMu.RLock
// and releases before invoking any child turn/sleep/store operations.
func (o *Orchestrator) CancelAndSleepEphemeralChildren(ctx context.Context, parentSessionID, reason string, emitParentWorkLog bool) {
	if o == nil {
		return
	}
	parentID := strings.TrimSpace(parentSessionID)
	if parentID == "" {
		return
	}
	if ctx == nil || ctx.Err() != nil {
		ctx = context.Background()
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		reason = "parent_closed"
	}

	type childSnapshot struct {
		id      string
		role    string
		harness protocol.HarnessKind
	}

	o.liveMu.RLock()
	var children []childSnapshot
	for id, ls := range o.live {
		if ls != nil && ls.ephemeral && ls.parentSessionID == parentID && id != parentID {
			children = append(children, childSnapshot{
				id:      id,
				role:    ls.role,
				harness: ls.harness,
			})
		}
	}
	o.liveMu.RUnlock()

	if len(children) == 0 {
		return
	}

	parentTurnID := o.ActiveTurnID(parentID)

	for _, ch := range children {
		// Notify watcher BEFORE CancelTurn/SleepSession so it atomically claims finalizeOnce
		// with the exact parent teardown reason (or suppresses emission on parent deletion)
		// and cannot race with a dying child emitting turn.completed or session.updated(stopped).
		emitCtx, emitCancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		handled := o.notifyEphemeralChildTornDown(emitCtx, parentID, ch.id, reason, emitParentWorkLog)
		emitCancel()

		if o.approvals != nil {
			o.approvals.CancelSessionApprovals(ch.id)
		}

		if childLS, ok := o.getLiveSession(ch.id); ok && childLS != nil {
			childLS.mu.Lock()
			var activeTurnID string
			if childLS.activeTurn != nil {
				activeTurnID = childLS.activeTurn.turnID
			}
			chHandle := childLS.handle
			childLS.mu.Unlock()
			if activeTurnID != "" && chHandle != nil {
				cancelCtx, cancelFn := context.WithTimeout(context.WithoutCancel(ctx), 1500*time.Millisecond)
				_ = chHandle.CancelTurn(cancelCtx, activeTurnID)
				cancelFn()
			}
		}

		sleepCtx, sleepCancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		_, _ = o.SleepSession(sleepCtx, ch.id)
		sleepCancel()

		if emitParentWorkLog && !handled && o.store != nil && o.hub != nil {
			fbCtx, fbCancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
			if _, pErr := o.store.GetSession(fbCtx, parentID); pErr == nil {
				title := ch.id
				model := ""
				effort := ""
				if childSess, sErr := o.store.GetSession(fbCtx, ch.id); sErr == nil {
					if strings.TrimSpace(childSess.Title) != "" {
						title = childSess.Title
					}
					model = childSess.Model
					effort = childSess.ReasoningEffort
				}
				wl := protocol.WorkLogPayload{
					EntryID: "peer_spawn_" + ch.id,
					TurnID:  parentTurnID,
					Kind:    "subagent",
					Title:   title,
					Summary: reason,
					Status:  "failed",
					Subagent: &protocol.SubagentRunMeta{
						ChildSessionID:  ch.id,
						Role:            ch.role,
						Harness:         ch.harness,
						Model:           model,
						ReasoningEffort: effort,
						Ephemeral:       true,
					},
				}
				if env, evErr := o.store.AppendEvent(fbCtx, parentID, parentTurnID, protocol.EventWorkLogEntry, wl); evErr == nil {
					o.hub.Publish(env)
				}
			}
			fbCancel()
		}
	}
}

// CloseSessionsInWorktree closes all live SessionHandles bound to worktreePath (or subdirectories)
// so Git worktree removal releases all subprocess working directory locks cleanly.
func (o *Orchestrator) CloseSessionsInWorktree(ctx context.Context, worktreePath string) error {
	trimmed := strings.TrimSpace(worktreePath)
	if trimmed == "" {
		return nil
	}
	target := normalizeComparePath(trimmed)

	// Step 1: Snapshot matched sessions BEFORE evicting from o.live so
	// CancelAndSleepEphemeralChildren and watcher teardown notifications see full lineage.
	type matchedMeta struct {
		id              string
		ephemeral       bool
		parentSessionID string
		role            string
		harness         protocol.HarnessKind
	}
	o.liveMu.RLock()
	matchedSet := make(map[string]struct{})
	var metas []matchedMeta
	for id, ls := range o.live {
		if ls != nil && isSubpathOrEqual(normalizeComparePath(ls.worktreePath), target) {
			matchedSet[id] = struct{}{}
			metas = append(metas, matchedMeta{
				id:              id,
				ephemeral:       ls.ephemeral,
				parentSessionID: ls.parentSessionID,
				role:            ls.role,
				harness:         ls.harness,
			})
		}
	}
	o.liveMu.RUnlock()

	if len(metas) == 0 {
		return nil
	}

	teardownCtx := ctx
	if teardownCtx == nil || teardownCtx.Err() != nil {
		teardownCtx = context.Background()
	}

	// Step 2: Tear down ephemeral children of matched non-ephemeral parents BEFORE evicting
	// matched sessions from o.live (covers both same-worktree and cross-worktree children).
	for _, m := range metas {
		if !m.ephemeral {
			o.CancelAndSleepEphemeralChildren(teardownCtx, m.id, "parent_closed", false)
		}
	}

	// Step 3: Notify watchers and cleanly sleep any remaining matched ephemeral children
	// (e.g., an isolated --worktree ephemeral child whose parent remains alive on another
	// worktree). Cross-worktree parents receive a terminal "failed" WorkLogEntry.
	for _, m := range metas {
		if !m.ephemeral {
			continue
		}
		_, parentAlsoClosing := matchedSet[m.parentSessionID]
		emitParentWorkLog := m.parentSessionID != "" && !parentAlsoClosing

		emitCtx, emitCancel := context.WithTimeout(context.WithoutCancel(teardownCtx), 3*time.Second)
		handled := o.notifyEphemeralChildTornDown(emitCtx, m.parentSessionID, m.id, "parent_closed", emitParentWorkLog)
		if emitParentWorkLog && !handled && o.store != nil && o.hub != nil {
			if _, pErr := o.store.GetSession(emitCtx, m.parentSessionID); pErr == nil {
				parentTurnID := o.ActiveTurnID(m.parentSessionID)
				title := m.id
				model := ""
				effort := ""
				if childSess, sErr := o.store.GetSession(emitCtx, m.id); sErr == nil {
					if strings.TrimSpace(childSess.Title) != "" {
						title = childSess.Title
					}
					model = childSess.Model
					effort = childSess.ReasoningEffort
				}
				wl := protocol.WorkLogPayload{
					EntryID: "peer_spawn_" + m.id,
					TurnID:  parentTurnID,
					Kind:    "subagent",
					Title:   title,
					Summary: "parent_closed",
					Status:  "failed",
					Subagent: &protocol.SubagentRunMeta{
						ChildSessionID:  m.id,
						Role:            m.role,
						Harness:         m.harness,
						Model:           model,
						ReasoningEffort: effort,
						Ephemeral:       true,
					},
				}
				if env, evErr := o.store.AppendEvent(emitCtx, m.parentSessionID, parentTurnID, protocol.EventWorkLogEntry, wl); evErr == nil {
					o.hub.Publish(env)
				}
			}
		}
		emitCancel()

		if _, stillLive := o.getLiveSession(m.id); stillLive {
			if o.approvals != nil {
				o.approvals.CancelSessionApprovals(m.id)
			}
			if childLS, ok := o.getLiveSession(m.id); ok && childLS != nil {
				childLS.mu.Lock()
				var activeTurnID string
				if childLS.activeTurn != nil {
					activeTurnID = childLS.activeTurn.turnID
				}
				chHandle := childLS.handle
				childLS.mu.Unlock()
				if activeTurnID != "" && chHandle != nil {
					cancelCtx, cancelFn := context.WithTimeout(context.WithoutCancel(teardownCtx), 1500*time.Millisecond)
					_ = chHandle.CancelTurn(cancelCtx, activeTurnID)
					cancelFn()
				}
			}
			sleepCtx, sleepCancel := context.WithTimeout(context.WithoutCancel(teardownCtx), 3*time.Second)
			_, _ = o.SleepSession(sleepCtx, m.id)
			sleepCancel()
		}
	}

	// Step 4: Evict any remaining matched live sessions from o.live and close their handles.
	o.liveMu.Lock()
	var matched []*liveSession
	for id, ls := range o.live {
		if ls != nil && isSubpathOrEqual(normalizeComparePath(ls.worktreePath), target) {
			matched = append(matched, ls)
			delete(o.live, id)
		}
	}
	o.liveMu.Unlock()

	var errs []error
	for _, ls := range matched {
		o.clearSessionCommands(ls.sessionID)
		if o.approvals != nil {
			o.approvals.CancelSessionApprovals(ls.sessionID)
		}
		if h := ls.getHandle(); h != nil {
			if err := h.Close(); err != nil {
				errs = append(errs, err)
			}
		}
		o.notifySessionClosed(ls.sessionID)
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
	sig := computeDiffSignature(diffPayload)
	for _, sess := range sessions {
		if sess.WorktreeID != worktreeID {
			continue
		}
		if ls, ok := o.getLiveSession(sess.ID); ok {
			ls.mu.Lock()
			ls.lastDiffPatch = diffPayload.Patch
			ls.lastDiffSig = sig
			ls.hasDiffBaseline = true
			ls.mu.Unlock()
		}
		if env, appErr := o.store.AppendEvent(ctx, sess.ID, "", protocol.EventDiffUpdated, diffPayload); appErr == nil {
			o.hub.Publish(env)
		}
	}
}

// ReconcileWorktreeDiff brings persisted non-archived sessions bound to worktreeID
// back into sync with the live worktree diff without bumping session updated_at_ms.
func (o *Orchestrator) ReconcileWorktreeDiff(ctx context.Context, worktreeID string, diffPayload protocol.DiffUpdatedPayload) {
	worktreeID = strings.TrimSpace(worktreeID)
	if worktreeID == "" || o == nil || o.store == nil {
		return
	}
	diffPayload.WorktreeID = worktreeID
	sessions, err := o.store.ListSessions(ctx, "", false)
	if err != nil {
		return
	}
	sig := computeDiffSignature(diffPayload)
	for _, sess := range sessions {
		if sess.WorktreeID != worktreeID {
			continue
		}
		if sess.Additions == diffPayload.TotalAdditions && sess.Deletions == diffPayload.TotalDeletions {
			continue
		}
		if ls, ok := o.getLiveSession(sess.ID); ok && ls != nil {
			ls.mu.Lock()
			ls.lastDiffPatch = diffPayload.Patch
			ls.lastDiffSig = sig
			ls.hasDiffBaseline = true
			ls.mu.Unlock()
		}
		if env, appErr := o.store.AppendEventPreservingUpdatedAt(ctx, sess.ID, "", protocol.EventDiffUpdated, diffPayload); appErr == nil {
			if o.hub != nil {
				o.hub.Publish(env)
			}
		}
	}
}

// isClosing reports whether Orchestrator shutdown has started.
func (o *Orchestrator) isClosing() bool {
	if o == nil {
		return true
	}
	o.bgMu.Lock()
	closing := o.closing || (o.bgCtx != nil && o.bgCtx.Err() != nil)
	o.bgMu.Unlock()
	return closing
}

// Close shuts down background workers, dynamic model catalog discovery, and all live SessionHandles.
func (o *Orchestrator) Close() error {
	o.bgMu.Lock()
	o.closing = true
	o.bgMu.Unlock()

	o.bgCancel()
	if o.catalogs != nil {
		o.catalogs.Close()
	}
	if o.quotas != nil {
		o.quotas.Close()
	}
	o.bgWG.Wait()

	o.liveMu.Lock()
	all := make([]*liveSession, 0, len(o.live))
	for id, ls := range o.live {
		all = append(all, ls)
		delete(o.live, id)
	}
	o.liveMu.Unlock()

	o.cmdMu.Lock()
	clear(o.sessionCommands)
	clear(o.sessionCmdMeta)
	clear(o.sessionCmdVer)
	clear(o.cmdCache)
	o.cmdMu.Unlock()

	var errs []error
	for _, ls := range all {
		o.approvals.CancelSessionApprovals(ls.sessionID)
		if h := ls.getHandle(); h != nil {
			if err := h.Close(); err != nil {
				errs = append(errs, err)
			}
		}
		o.notifySessionClosed(ls.sessionID)
	}
	o.conflictSteerMu.Lock()
	clear(o.conflictSteered)
	o.conflictSteerMu.Unlock()
	return errors.Join(errs...)
}

// HandlePeerOverlapsUpdated evaluates policy.SteerOnConflict when project overlaps change,
// sending at most one single-line SteerTurn warning per (targetSession, otherSession, filePath)
// for actively working sessions (not waiting for approval) colliding with other currently working
// sessions, when the target harness supports mid-turn steering.
func (o *Orchestrator) HandlePeerOverlapsUpdated(ctx context.Context, _ string, overlaps []protocol.FileOverlap, policy protocol.PeerPolicy) {
	if !policy.SteerOnConflict || policy.Policy == protocol.PeerPolicyOff || len(overlaps) == 0 {
		return
	}
	if ctx == nil {
		ctx = o.bgCtx
	}
	for _, ov := range overlaps {
		filePath := strings.TrimSpace(ov.FilePath)
		if filePath == "" || len(ov.SessionIDs) < 2 {
			continue
		}
		for i, targetID := range ov.SessionIDs {
			if o.hasPendingApproval(targetID) {
				continue
			}
			ls, ok := o.getLiveSession(targetID)
			h := ls.getHandle()
			if !ok || ls == nil || h == nil || !h.Capabilities().CanSteer {
				continue
			}
			ls.mu.Lock()
			var activeTurnID string
			if ls.activeTurn != nil {
				activeTurnID = ls.activeTurn.turnID
			}
			ls.mu.Unlock()
			if activeTurnID == "" {
				continue
			}

			var (
				newKeys     []conflictSteerKey
				otherLabels []string
			)
			o.conflictSteerMu.Lock()
			for j, otherID := range ov.SessionIDs {
				if j == i || otherID == targetID {
					continue
				}
				// Defense-in-depth: never steer or cite a sibling session that is no longer actively working.
				if !o.IsSessionWorking(otherID) {
					continue
				}
				k := conflictSteerKey{
					targetSessionID: targetID,
					otherSessionID:  otherID,
					filePath:        filePath,
				}
				if _, already := o.conflictSteered[k]; already {
					continue
				}
				o.conflictSteered[k] = struct{}{}
				newKeys = append(newKeys, k)
				label := otherID
				if j < len(ov.SessionTitles) && strings.TrimSpace(ov.SessionTitles[j]) != "" {
					label = fmt.Sprintf("%s(%s)", otherID, compactHandoffText(ov.SessionTitles[j], 32))
				}
				otherLabels = append(otherLabels, label)
			}
			o.conflictSteerMu.Unlock()

			if len(newKeys) == 0 {
				continue
			}

			notice := fmt.Sprintf(
				"[skein peer overlap] %s is also touched or claimed by %s; coordinate before overwriting.",
				compactHandoffText(filePath, 120),
				strings.Join(otherLabels, ", "),
			)
			if _, err := o.SteerTurn(ctx, protocol.SteerTurnParams{
				SessionID:   targetID,
				TurnID:      activeTurnID,
				Instruction: notice,
			}, ""); err != nil {
				o.conflictSteerMu.Lock()
				for _, k := range newKeys {
					delete(o.conflictSteered, k)
				}
				o.conflictSteerMu.Unlock()
			}
		}
	}
}

func (o *Orchestrator) clearConflictSteerForSession(sessionID string) {
	o.conflictSteerMu.Lock()
	for k := range o.conflictSteered {
		if k.targetSessionID == sessionID || k.otherSessionID == sessionID {
			delete(o.conflictSteered, k)
		}
	}
	o.conflictSteerMu.Unlock()
}

func (o *Orchestrator) reactivateArchivedSession(ctx context.Context, sessionID string) (protocol.Session, error) {
	changed, err := o.store.UnarchiveSessionIfArchived(ctx, sessionID)
	if err != nil {
		return protocol.Session{}, err
	}
	sess, err := o.store.GetSession(ctx, sessionID)
	if err != nil {
		return protocol.Session{}, err
	}
	sess.Archived = false
	if changed {
		if env, evErr := o.store.AppendEvent(ctx, sess.ID, "", protocol.EventSessionUpdated, sess); evErr == nil {
			sess.LastSeq = env.Seq
			if o.hub != nil {
				o.hub.Publish(env)
			}
		}
	}
	return sess, nil
}

func (o *Orchestrator) ensureSessionForTurn(
	ctx context.Context,
	sessionID string,
	prompt string,
	attachments []protocol.ContextAttachment,
	hopDepth int,
	autoReactivate bool,
) (*liveSession, protocol.Session, error) {
	sess, err := o.store.GetSession(ctx, sessionID)
	if err != nil {
		return nil, protocol.Session{}, err
	}
	_, _, isDirectRole := o.shouldUseDirectRoleDispatch(prompt, attachments, sess.Ephemeral, hopDepth)
	if autoReactivate && sess.Archived {
		if existing, ok := o.getLiveSession(sessionID); !ok || existing == nil {
			if !isDirectRole {
				if _, ok := o.lookupDriver(sess.Harness); !ok {
					return nil, protocol.Session{}, protocol.NewRPCError(
						protocol.CodeHarnessUnavailable,
						protocol.ErrHarnessUnavailable,
						fmt.Sprintf("no driver registered for harness %q", sess.Harness),
						map[string]any{"harness": string(sess.Harness)},
					)
				}
			}
			proj, pErr := o.store.GetProject(ctx, sess.ProjectID)
			if pErr != nil {
				return nil, protocol.Session{}, pErr
			}
			if _, _, wtErr := o.resolveSessionWorktree(ctx, proj, sess.WorktreeID); wtErr != nil {
				return nil, protocol.Session{}, wtErr
			}
		}
		unarchived, uErr := o.reactivateArchivedSession(ctx, sessionID)
		if uErr != nil {
			return nil, protocol.Session{}, uErr
		}
		sess = unarchived
	}
	var ls *liveSession
	if existing, ok := o.getLiveSession(sessionID); ok && existing != nil {
		ls = existing
	} else if isDirectRole {
		ls, sess, err = o.ensureLightweightLiveSession(ctx, sess)
		if err != nil {
			return nil, protocol.Session{}, err
		}
	} else {
		ls, sess, err = o.ensureLiveSession(ctx, sessionID)
		if err != nil {
			return nil, protocol.Session{}, err
		}
	}
	if autoReactivate {
		sess.Archived = false
	}
	return ls, sess, nil
}

func (o *Orchestrator) ensureLightweightLiveSession(ctx context.Context, sess protocol.Session) (*liveSession, protocol.Session, error) {
	if ls, ok := o.getLiveSession(sess.ID); ok && ls != nil {
		return ls, sess, nil
	}
	proj, err := o.store.GetProject(ctx, sess.ProjectID)
	if err != nil {
		return nil, protocol.Session{}, err
	}
	wtID, wtPath, err := o.resolveSessionWorktree(ctx, proj, sess.WorktreeID)
	if err != nil {
		return nil, protocol.Session{}, err
	}
	ls := &liveSession{
		sessionID:       sess.ID,
		projectID:       sess.ProjectID,
		parentSessionID: strings.TrimSpace(sess.ParentSessionID),
		role:            protocol.NormalizeRoleName(sess.Role),
		ephemeral:       sess.Ephemeral,
		worktreeID:      wtID,
		worktreePath:    wtPath,
		harness:         sess.Harness,
		toolKinds:       make(map[string]string),
	}
	o.liveMu.Lock()
	if existing, raced := o.live[sess.ID]; raced && existing != nil {
		o.liveMu.Unlock()
		return existing, sess, nil
	}
	o.live[sess.ID] = ls
	o.liveMu.Unlock()
	return ls, sess, nil
}

func (o *Orchestrator) attachHandleToLive(ctx context.Context, ls *liveSession) (adapter.SessionHandle, error) {
	if ls == nil {
		return nil, protocol.NewRPCError(protocol.CodeInternalError, protocol.ErrInternal, "live session is nil", nil)
	}
	if h := ls.getHandle(); h != nil {
		return h, nil
	}
	sess, err := o.store.GetSession(ctx, ls.sessionID)
	if err != nil {
		return nil, err
	}
	drv, ok := o.lookupDriver(sess.Harness)
	if !ok {
		return nil, protocol.NewRPCError(
			protocol.CodeHarnessUnavailable,
			protocol.ErrHarnessUnavailable,
			fmt.Sprintf("no driver registered for harness %q", sess.Harness),
			map[string]any{"harness": string(sess.Harness)},
		)
	}
	resumeToken := o.loadResumeTokenForHarness(ctx, sess.ProjectID, sess.ID, sess.Harness)
	sink := &sessionEventSink{
		orch: o,
		ls:   ls,
	}
	handle, err := drv.StartSession(ctx, o.buildSessionConfig(
		sess.ID,
		sess.ProjectID,
		resumeToken,
		ls.worktreePath,
		sess.Harness,
		sess.Model,
		sess.ReasoningEffort,
		sess.AccessMode,
		sink,
	))
	if err != nil {
		return nil, toRPCError(err)
	}
	if handle == nil {
		return nil, protocol.NewRPCError(
			protocol.CodeInternalError,
			protocol.ErrInternal,
			"harness driver returned nil session handle",
			map[string]any{"harness": string(sess.Harness)},
		)
	}

	o.liveMu.Lock()
	if cur, exists := o.live[ls.sessionID]; !exists || cur != ls {
		o.liveMu.Unlock()
		_ = handle.Close()
		return nil, protocol.NewRPCError(
			protocol.CodeConflict,
			protocol.ErrSessionBusy,
			"session was closed while attaching harness",
			map[string]any{"session_id": ls.sessionID},
		)
	}
	ls.mu.Lock()
	if ls.handle != nil {
		existing := ls.handle
		ls.mu.Unlock()
		o.liveMu.Unlock()
		_ = handle.Close()
		return existing, nil
	}
	ls.handle = handle
	ls.mu.Unlock()
	o.liveMu.Unlock()

	sess.Capabilities = handle.Capabilities()
	if sess.Model == "" {
		if resolved := resolveHandleActiveModel(handle); resolved != "" {
			sess.Model = resolved
		}
	}
	_ = o.store.UpdateSession(ctx, sess)
	if rtp, ok := handle.(adapter.ResumeTokenProvider); ok {
		_ = o.persistResumeTokenForHarness(ctx, sess.ProjectID, sess.ID, sess.Harness, rtp.ResumeToken())
	}

	o.attachModelCatalogObserver(sess.Harness, handle)
	o.attachQuotaLiveObserver(sess.Harness, handle)
	o.attachCommandObserver(sess.ID, handle)
	return handle, nil
}

func (o *Orchestrator) ensureLiveSession(ctx context.Context, sessionID string) (*liveSession, protocol.Session, error) {
	sess, err := o.store.GetSession(ctx, sessionID)
	if err != nil {
		return nil, protocol.Session{}, err
	}

	if ls, ok := o.getLiveSession(sessionID); ok {
		if ls.getHandle() == nil {
			if _, attachErr := o.attachHandleToLive(ctx, ls); attachErr != nil {
				return nil, protocol.Session{}, attachErr
			}
			if fresh, gErr := o.store.GetSession(ctx, sessionID); gErr == nil {
				sess = fresh
			}
		}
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
		sessionID:       sess.ID,
		projectID:       sess.ProjectID,
		parentSessionID: strings.TrimSpace(sess.ParentSessionID),
		role:            protocol.NormalizeRoleName(sess.Role),
		ephemeral:       sess.Ephemeral,
		worktreeID:      wtID,
		worktreePath:    wtPath,
		harness:         sess.Harness,
		toolKinds:       make(map[string]string),
	}
	sink := &sessionEventSink{
		orch: o,
		ls:   ls,
	}

	handle, err := drv.StartSession(ctx, o.buildSessionConfig(
		sess.ID,
		sess.ProjectID,
		resumeToken,
		wtPath,
		sess.Harness,
		sess.Model,
		sess.ReasoningEffort,
		sess.AccessMode,
		sink,
	))
	if err != nil {
		return nil, protocol.Session{}, toRPCError(err)
	}

	ls.handle = handle
	sess.Capabilities = handle.Capabilities()
	if sess.Model == "" {
		if resolved := resolveHandleActiveModel(handle); resolved != "" {
			sess.Model = resolved
		}
	}
	_ = o.store.UpdateSession(ctx, sess)
	if rtp, ok := handle.(adapter.ResumeTokenProvider); ok {
		_ = o.persistResumeTokenForHarness(ctx, sess.ProjectID, sess.ID, sess.Harness, rtp.ResumeToken())
	}

	o.liveMu.Lock()
	if existing, raced := o.live[sessionID]; raced {
		o.liveMu.Unlock()
		_ = handle.Close()
		if existing.getHandle() == nil {
			if _, attachErr := o.attachHandleToLive(ctx, existing); attachErr != nil {
				return nil, protocol.Session{}, attachErr
			}
		}
		return existing, sess, nil
	}
	o.live[sessionID] = ls
	o.liveMu.Unlock()

	o.attachModelCatalogObserver(sess.Harness, handle)
	o.attachQuotaLiveObserver(sess.Harness, handle)
	o.attachCommandObserver(sessionID, handle)

	return ls, sess, nil
}

func (o *Orchestrator) lookupDriver(kind protocol.HarnessKind) (adapter.Driver, bool) {
	o.driversMu.RLock()
	d, ok := o.drivers[kind]
	o.driversMu.RUnlock()
	return d, ok
}

// DriverForHarness returns the registered adapter.Driver for kind, if present.
func (o *Orchestrator) DriverForHarness(kind protocol.HarnessKind) (adapter.Driver, bool) {
	return o.lookupDriver(kind)
}

// ActiveSessionCountForHarness returns the number of live (in-memory attached) sessions
// currently using the specified harness kind.
func (o *Orchestrator) ActiveSessionCountForHarness(kind protocol.HarnessKind) int {
	o.liveMu.RLock()
	defer o.liveMu.RUnlock()
	count := 0
	for _, ls := range o.live {
		if ls != nil && ls.harness == kind {
			count++
		}
	}
	return count
}

// ProbeSingleHarness forces a fresh Probe() of one registered harness driver and updates
// Orchestrator's lastProbed cache so newly upgraded binaries report their updated version.
func (o *Orchestrator) ProbeSingleHarness(ctx context.Context, kind protocol.HarnessKind) (protocol.HarnessInfo, bool) {
	drv, ok := o.lookupDriver(kind)
	if !ok {
		return protocol.HarnessInfo{}, false
	}
	probed := o.probeDrivers(ctx, []adapter.Driver{drv})
	if len(probed) == 0 {
		return protocol.HarnessInfo{}, false
	}
	o.setLastProbed(probed[0])
	return probed[0], true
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
		if strings.TrimSpace(wt.ProjectID) != strings.TrimSpace(proj.ID) {
			return "", "", nil, protocol.NewPeerScopeDeniedError(
				"worktree belongs to a different project",
				map[string]any{
					"worktree_id":         wt.ID,
					"worktree_project_id": wt.ProjectID,
					"project_id":          proj.ID,
				},
			)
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
	harness := ls.harness
	payload := customPayload
	if useDefaultPayload {
		payload = protocol.TurnStartedPayload{
			TurnID:      ts.turnID,
			Prompt:      ts.prompt,
			Attachments: slices.Clone(ts.attachments),
			Harness:     harness,
		}
	} else if ts.hasInjectedPreamble {
		// Ensure adapters that echo req.Prompt / req.Attachments into EventTurnStarted still record
		// the clean user prompt and attachments on the canonical timeline without raw preamble XML.
		if p, ok := decodeAs[protocol.TurnStartedPayload](customPayload); ok {
			p.Prompt = ts.prompt
			p.Attachments = slices.Clone(ts.attachments)
			if p.TurnID == "" {
				p.TurnID = ts.turnID
			}
			if harness != "" {
				p.Harness = harness
			}
			payload = p
		}
	}
	clientMsgID := ts.clientMsgID
	ls.mu.Unlock()

	if !useDefaultPayload && harness != "" {
		var err error
		payload, err = withOptionalTurnHarness(payload, harness)
		if err != nil {
			return err
		}
	}
	payload = sanitizeTurnEventPayloadAttachments(protocol.EventTurnStarted, payload)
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
	if !ls.hasPendingSteerLocked(st) {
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
			Attachments: slices.Clone(st.attachments),
			Annotations: slices.Clone(st.annotations),
		}
	} else if st.hasInjectedAttachments {
		// Ensure adapters that echo req.Attachments into EventTurnSteered still record
		// the clean user attachments on the canonical timeline without hydrated mention XML.
		if p, ok := decodeAs[protocol.TurnSteeredPayload](customPayload); ok {
			p.Attachments = slices.Clone(st.attachments)
			if p.TurnID == "" {
				p.TurnID = st.turnID
			}
			payload = p
		}
	}
	clientMsgID := st.clientMsgID
	ls.mu.Unlock()

	payload = sanitizeTurnEventPayloadAttachments(protocol.EventTurnSteered, payload)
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
	ls.removePendingSteerLocked(st)
	ls.mu.Unlock()

	o.hub.Publish(env)
	return nil
}

func (o *Orchestrator) computeWorktreeDiff(ctx context.Context, projectID, worktreePath string) (protocol.DiffUpdatedPayload, error) {
	isFolder := false
	if o.store != nil && strings.TrimSpace(projectID) != "" {
		if proj, err := o.store.GetProject(ctx, projectID); err == nil && !proj.IsGit() {
			isFolder = true
		}
	}
	if isFolder && o.folderTracker != nil {
		diff, err := o.folderTracker.ComputeDiff(ctx, worktreePath)
		if err != nil {
			return protocol.DiffUpdatedPayload{}, err
		}
		enrichDiffWithBackups(worktreePath, &diff)
		return diff, nil
	}
	if o.worktreeMgr != nil {
		diff, err := o.worktreeMgr.Diff(ctx, worktreePath)
		if err == nil {
			enrichDiffWithBackups(worktreePath, &diff)
			return diff, nil
		}
		if o.folderTracker != nil {
			if _, _, kind, detErr := o.worktreeMgr.DetectWorkspace(ctx, worktreePath); detErr == nil && kind == protocol.WorkspaceKindFolder {
				fDiff, fErr := o.folderTracker.ComputeDiff(ctx, worktreePath)
				if fErr != nil {
					return protocol.DiffUpdatedPayload{}, fErr
				}
				enrichDiffWithBackups(worktreePath, &fDiff)
				return fDiff, nil
			}
		}
		return protocol.DiffUpdatedPayload{}, err
	}
	if o.folderTracker != nil {
		diff, err := o.folderTracker.ComputeDiff(ctx, worktreePath)
		if err != nil {
			return protocol.DiffUpdatedPayload{}, err
		}
		enrichDiffWithBackups(worktreePath, &diff)
		return diff, nil
	}
	return protocol.DiffUpdatedPayload{}, errors.New("no diff tracker available")
}

func (o *Orchestrator) triggerBackgroundDiffRefresh(ls *liveSession, turnID string) {
	if ls == nil || (o.worktreeMgr == nil && o.folderTracker == nil) || strings.TrimSpace(ls.worktreePath) == "" {
		return
	}
	ls.mu.Lock()
	if ls.diffRefreshActive {
		ls.diffRefreshDirty = true
		if turnID != "" {
			ls.diffPendingTurnID = turnID
		}
		ls.mu.Unlock()
		return
	}
	ls.diffRefreshActive = true
	ls.diffRefreshDirty = false
	ls.diffPendingTurnID = ""
	ls.mu.Unlock()

	started := o.goBg(func() {
		released := false
		defer func() {
			if released {
				return
			}
			ls.mu.Lock()
			ls.diffRefreshActive = false
			ls.diffRefreshDirty = false
			ls.diffPendingTurnID = ""
			ls.mu.Unlock()
		}()

		curTurnID := turnID
		for {
			o.runBackgroundDiffRefreshPass(ls, curTurnID)

			ls.mu.Lock()
			if ls.diffRefreshDirty && o.bgCtx.Err() == nil {
				curTurnID = ls.diffPendingTurnID
				ls.diffRefreshDirty = false
				ls.diffPendingTurnID = ""
				ls.mu.Unlock()
				continue
			}
			ls.diffRefreshActive = false
			ls.diffRefreshDirty = false
			ls.diffPendingTurnID = ""
			released = true
			ls.mu.Unlock()
			return
		}
	})
	if !started {
		ls.mu.Lock()
		ls.diffRefreshActive = false
		ls.diffRefreshDirty = false
		ls.diffPendingTurnID = ""
		ls.mu.Unlock()
	}
}

func (o *Orchestrator) runBackgroundDiffRefreshPass(ls *liveSession, turnID string) {
	ls.diffMu.Lock()
	defer ls.diffMu.Unlock()

	if o.bgCtx.Err() != nil {
		return
	}
	// Let an already-started short git diff finish naturally instead of forcibly
	// terminating git mid-flight (on Windows, terminating the git.exe shim can
	// leave a child process holding stdout/stderr pipes open).
	diffRunCtx, diffRunCancel := context.WithTimeout(context.Background(), 3*time.Second)
	diffPayload, err := o.computeWorktreeDiff(diffRunCtx, ls.projectID, ls.worktreePath)
	diffRunCancel()
	if err != nil || o.bgCtx.Err() != nil {
		return
	}
	if ls.worktreeID != "" {
		diffPayload.WorktreeID = ls.worktreeID
	}

	diffCtx, cancel := context.WithTimeout(o.bgCtx, 5*time.Second)
	defer cancel()

	diffSig := computeDiffSignature(diffPayload)
	ls.mu.Lock()
	hadBaseline := ls.hasDiffBaseline
	unchanged := (hadBaseline && ls.lastDiffSig == diffSig) ||
		(!hadBaseline && diffSig == "")
	ls.lastDiffPatch = diffPayload.Patch
	ls.lastDiffSig = diffSig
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

	if unchanged && !hadBaseline && diffSig == "" && o.hasStaleSessionDiffStats(diffCtx, ls) {
		unchanged = false
	}

	if diffSig == "" && ls.worktreeID != "" {
		o.markWorktreeCleanBaseline(ls.worktreeID)
	}

	if unchanged {
		return
	}

	// Always append & publish EventDiffUpdated for the triggering session (with turnID) FIRST
	// so PeerPresenceTracker attributes the diff delta to ls.sessionID before any sibling fan-out
	// event (TurnID="") advances worktreeDiffFiles[wtKey].
	if env, appErr := o.store.AppendEvent(diffCtx, ls.sessionID, turnID, protocol.EventDiffUpdated, diffPayload); appErr == nil {
		o.hub.Publish(env)
	}
	if ls.worktreeID == "" {
		return
	}

	// Shared-worktree diff fan-out: notify ALL non-archived sibling sessions bound to ls.worktreeID.
	sessions, listErr := o.store.ListSessions(diffCtx, ls.projectID, false)
	if listErr != nil {
		return
	}
	for _, sess := range sessions {
		if sess.WorktreeID != ls.worktreeID || sess.ID == ls.sessionID {
			continue
		}
		if sib, ok := o.getLiveSession(sess.ID); ok && sib != nil {
			sib.mu.Lock()
			if sib.activeTurn == nil {
				sib.lastDiffPatch = diffPayload.Patch
				sib.lastDiffSig = diffSig
				sib.hasDiffBaseline = true
			}
			sib.mu.Unlock()
		}
		if env, appErr := o.store.AppendEvent(diffCtx, sess.ID, "", protocol.EventDiffUpdated, diffPayload); appErr == nil {
			o.hub.Publish(env)
		}
	}
}

func (o *Orchestrator) markWorktreeCleanBaseline(worktreeID string) {
	if o == nil || strings.TrimSpace(worktreeID) == "" {
		return
	}
	o.peerHooksMu.RLock()
	provider := o.peerAwareness
	o.peerHooksMu.RUnlock()
	if marker, ok := provider.(worktreeBaselineMarker); ok && marker != nil {
		marker.MarkWorktreeCleanBaseline(worktreeID)
	}
}

func (o *Orchestrator) hasStaleSessionDiffStats(ctx context.Context, ls *liveSession) bool {
	if ls.worktreeID != "" {
		if sessions, err := o.store.ListSessions(ctx, ls.projectID, false); err == nil {
			foundSelf := false
			for _, sess := range sessions {
				if sess.WorktreeID != ls.worktreeID {
					continue
				}
				if sess.ID == ls.sessionID {
					foundSelf = true
				}
				if sess.Additions != 0 || sess.Deletions != 0 {
					return true
				}
			}
			if foundSelf {
				return false
			}
		}
	}
	sess, err := o.store.GetSession(ctx, ls.sessionID)
	return err == nil && (sess.Additions != 0 || sess.Deletions != 0)
}

type sessionEventSink struct {
	orch *Orchestrator
	ls   *liveSession
}

func (s *sessionEventSink) Emit(ctx context.Context, typ protocol.EventType, turnID string, payload any) error {
	if s.orch.isClosing() && (typ == protocol.EventSessionError || typ == protocol.EventSessionUpdated || typ == protocol.EventSessionBackgroundUpdated) {
		return nil
	}

	if typ == protocol.EventSessionBackgroundUpdated {
		bg, ok := decodeAs[protocol.SessionBackgroundPayload](payload)
		if !ok {
			return nil
		}
		normItems := protocol.NormalizeBackgroundActivities(bg.BackgroundActivities)
		subagents := max(0, bg.BackgroundSubagents)
		tools := max(0, bg.BackgroundTools)
		if len(normItems) > 0 {
			iSub, iTool := protocol.SummarizeBackgroundActivities(normItems)
			subagents = max(subagents, iSub)
			tools = max(tools, iTool)
		}
		s.ls.mu.Lock()
		prevSub, prevTool, prevItems := mergeLiveBackgroundLocked(s.ls)
		s.ls.backgroundSubagents = subagents
		s.ls.backgroundTools = tools
		s.ls.backgroundActivities = normItems
		nextSub, nextTool, nextItems := mergeLiveBackgroundLocked(s.ls)
		changed := prevSub != nextSub || prevTool != nextTool || !protocol.EqualBackgroundActivities(prevItems, nextItems)
		s.ls.mu.Unlock()
		if changed {
			s.orch.publishBackgroundState(s.ls.sessionID, nextSub, nextTool, nextItems)
		}
		return nil
	}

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
	isStoppedTransition := false

	switch typ {
	case protocol.EventTurnStarted:
		s.ls.mu.Lock()
		var ts *turnState
		if s.ls.activeTurn != nil && (turnID == "" || s.ls.activeTurn.turnID == turnID) {
			ts = s.ls.activeTurn
		}
		harness := s.ls.harness
		s.ls.mu.Unlock()
		if ts != nil {
			return s.orch.logTurnStarted(ctx, s.ls, ts, turnID, payload, false)
		}
		if harness != "" {
			if enriched, err := withOptionalTurnHarness(outPayload, harness); err == nil {
				outPayload = enriched
			}
		}

	case protocol.EventTurnSteered:
		s.ls.mu.Lock()
		st := s.ls.matchPendingSteerLocked(turnID)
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

	case protocol.EventSessionError:
		if errPayload, ok := decodeAs[protocol.SessionErrorPayload](payload); ok {
			if (errPayload.Error.ErrorCode == "" || errPayload.Error.ErrorCode == protocol.ErrInternal) &&
				protocol.IsQuotaExhaustedMessage(errPayload.Error.Message) {
				errPayload.Error.Code = protocol.CodeRateLimited
				errPayload.Error.ErrorCode = protocol.ErrQuotaExhausted
				outPayload = errPayload
			}
		}

	case protocol.EventSessionUpdated:
		if updated, ok := decodeAs[protocol.Session](payload); ok {
			isStoppedTransition = updated.Status == protocol.SessionStopped
			if cur, err := s.orch.store.GetSession(ctx, s.ls.sessionID); err == nil {
				if cand := strings.TrimSpace(updated.Title); cand != "" {
					titleLocale, userLocked := s.orch.sessionTitleMeta(ctx, s.ls)
					if protocol.ShouldAcceptUpstreamAutoTitle(cur.Title, cand, titleLocale, userLocked) {
						cur.Title = cand
					}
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
				if updated.Status != "" {
					cur.Status = updated.Status
				}
				if isStoppedTransition {
					cur.UnreadApprovals = 0
				}
				if updated.SourceContext != nil {
					cp := *updated.SourceContext
					cur.SourceContext = &cp
				}
				if updated.Capabilities != (protocol.Capabilities{}) {
					cur.Capabilities = updated.Capabilities
				}
				_ = s.orch.store.UpdateSession(ctx, cur)
				outPayload = cur
			}
		}

	case protocol.EventToolCallStarted:
		if tc, ok := decodeAs[protocol.ToolCallPayload](payload); ok {
			if tc.ToolCallID != "" {
				s.ls.mu.Lock()
				s.ls.toolKinds[tc.ToolCallID] = tc.Kind
				s.ls.mu.Unlock()
			}
			if isFileMutatingTool(tc.Kind, tc.Name) && s.orch != nil && s.orch.officeBackups != nil {
				var targets []string
				for _, loc := range tc.Locations {
					if strings.TrimSpace(loc.Path) != "" {
						targets = append(targets, loc.Path)
					}
				}
				targets = append(targets, extractPathsFromToolInput(tc.Input)...)
				if len(targets) > 0 {
					s.orch.BackupOfficeFilesBeforeEdit(s.ls.worktreePath, targets)
				}
			}
		}

	case protocol.EventDiffUpdated:
		if diff, ok := decodeAs[protocol.DiffUpdatedPayload](payload); ok {
			sig := computeDiffSignature(diff)
			s.ls.mu.Lock()
			s.ls.lastDiffPatch = diff.Patch
			s.ls.lastDiffSig = sig
			s.ls.hasDiffBaseline = true
			s.ls.mu.Unlock()
		}

	case protocol.EventTurnCompleted:
		if completed, ok := decodeAs[protocol.TurnCompletedPayload](payload); ok {
			outPayload = s.enrichTurnCompletedPayload(ctx, turnID, completed)
		}
	}

	var (
		env protocol.EventEnvelope
		err error
	)
	if isStoppedTransition {
		env, err = s.orch.store.AppendEventPreservingUpdatedAt(ctx, s.ls.sessionID, turnID, typ, outPayload)
	} else {
		env, err = s.orch.store.AppendEvent(ctx, s.ls.sessionID, turnID, typ, outPayload)
	}
	if err != nil {
		return err
	}

	switch typ {
	case protocol.EventTurnCompleted:
		completed, hasCompleted := decodeAs[protocol.TurnCompletedPayload](outPayload)
		stopReason := ""
		if hasCompleted {
			stopReason = completed.StopReason
		}
		// Clear activeTurn BEFORE recording usage or publishing turn.completed so
		// callers reacting immediately to turn.completed never race into ERR_SESSION_BUSY.
		var nextQueued *queuedTurn
		s.ls.mu.Lock()
		if s.ls.activeTurn != nil && (turnID == "" || s.ls.activeTurn.turnID == turnID) {
			s.ls.activeTurn = nil
		}
		s.ls.pendingSteers = nil
		// Never auto-dispatch queued turns onto a failed/errored session (e.g. quota exhausted);
		// only auto-dispatch on normal completion or explicit interrupt-and-send.
		if len(s.ls.queuedTurns) > 0 && ((stopReason != "cancelled" && stopReason != "error") || s.ls.queuedTurns[0].interruptDispatch) {
			item := s.ls.queuedTurns[0]
			s.ls.queuedTurns = s.ls.queuedTurns[1:]
			s.ls.dispatchingCount++
			nextQueued = &item
		}
		s.ls.mu.Unlock()
		s.orch.approvals.CancelSessionApprovals(s.ls.sessionID)
		s.orch.clearConflictSteerForSession(s.ls.sessionID)
		if hasCompleted {
			s.recordTurnCompletedUsage(ctx, env, turnID, completed)
		}
		s.orch.hub.Publish(env)
		harness := s.ls.harness
		if h := s.ls.getHandle(); h != nil {
			if hk := h.Kind(); hk != "" {
				harness = hk
			}
			if rtp, ok := h.(adapter.ResumeTokenProvider); ok {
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
		s.orch.hub.Publish(env)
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

	case protocol.EventSessionUpdated:
		s.orch.hub.Publish(env)
		isErrorTransition := false
		if updated, ok := decodeAs[protocol.Session](outPayload); ok && updated.Status == protocol.SessionError {
			isErrorTransition = true
		}
		if isStoppedTransition || isErrorTransition {
			s.ls.mu.Lock()
			prevSub, prevTool, prevItems := mergeLiveBackgroundLocked(s.ls)
			hadBg := prevSub > 0 || prevTool > 0 || len(prevItems) > 0
			s.ls.backgroundSubagents = 0
			s.ls.backgroundTools = 0
			s.ls.backgroundActivities = nil
			s.ls.daemonBgActivities = nil
			s.ls.mu.Unlock()
			if hadBg {
				s.orch.publishBackgroundState(s.ls.sessionID, 0, 0, nil)
			}
		}
		if isStoppedTransition {
			if h := s.ls.getHandle(); h != nil {
				if rtp, ok := h.(adapter.ResumeTokenProvider); ok {
					harness := s.ls.harness
					if hk := h.Kind(); hk != "" {
						harness = hk
					}
					_ = s.orch.persistResumeTokenForHarness(ctx, s.ls.projectID, s.ls.sessionID, harness, rtp.ResumeToken())
				}
			}
			s.orch.liveMu.Lock()
			evicted := s.orch.live[s.ls.sessionID] == s.ls
			if evicted {
				delete(s.orch.live, s.ls.sessionID)
			}
			s.orch.liveMu.Unlock()
			if evicted {
				s.orch.clearSessionCommands(s.ls.sessionID)
				s.orch.notifySessionClosed(s.ls.sessionID)
			}
		}

	case protocol.EventSessionError:
		errPayload, hasErrPayload := decodeAs[protocol.SessionErrorPayload](outPayload)
		if !hasErrPayload || !errPayload.Recoverable || protocol.IsQuotaExhaustedRPCError(&errPayload.Error) {
			// Clear activeTurn/steers BEFORE publishing fatal or quota-exhausted session errors so
			// watchers/callers reacting immediately (e.g., switch_harness, ephemeral auto-sleep)
			// never race into ERR_SESSION_BUSY or stale approval state.
			s.ls.mu.Lock()
			if !hasErrPayload || !errPayload.Recoverable {
				s.ls.activeTurn = nil
			}
			s.ls.pendingSteers = nil
			s.ls.mu.Unlock()
			s.orch.approvals.CancelSessionApprovals(s.ls.sessionID)
		}
		s.orch.clearConflictSteerForSession(s.ls.sessionID)
		s.orch.hub.Publish(env)

	default:
		s.orch.hub.Publish(env)
	}

	return nil
}

func resolveHandleActiveModel(handle adapter.SessionHandle) string {
	if handle == nil {
		return ""
	}
	if amp, ok := handle.(adapter.ActiveModelProvider); ok {
		return strings.TrimSpace(amp.ActiveModel())
	}
	return ""
}

func (s *sessionEventSink) enrichTurnCompletedPayload(ctx context.Context, turnID string, completed protocol.TurnCompletedPayload) protocol.TurnCompletedPayload {
	var activeStartedAt time.Time
	if s.ls != nil {
		s.ls.mu.Lock()
		if active := s.ls.activeTurn; active != nil && !active.startedAt.IsZero() {
			tid := strings.TrimSpace(turnID)
			cid := strings.TrimSpace(completed.TurnID)
			if (tid == "" || active.turnID == tid) && (cid == "" || active.turnID == cid) {
				activeStartedAt = active.startedAt
			}
		}
		s.ls.mu.Unlock()
	}
	if !activeStartedAt.IsZero() {
		if wallMs := time.Since(activeStartedAt).Milliseconds(); wallMs > completed.DurationMs {
			completed.DurationMs = wallMs
		}
	}

	h := s.ls.getHandle()
	harness := completed.Harness
	if harness == "" && h != nil {
		if hk := h.Kind(); hk != "" {
			harness = hk
		}
	}
	if harness == "" {
		harness = s.ls.harness
	}

	model := strings.TrimSpace(completed.Model)
	if model == "" {
		model = resolveHandleActiveModel(h)
	}
	if (harness == "" || model == "") && s.orch != nil && s.orch.store != nil {
		if sess, err := s.orch.store.GetSession(ctx, s.ls.sessionID); err == nil {
			if harness == "" {
				harness = sess.Harness
			}
			if model == "" {
				model = strings.TrimSpace(sess.Model)
			}
		}
	}

	completed.Harness = harness
	completed.Model = model
	if completed.Usage != nil {
		u := *completed.Usage
		var resolver protocol.PricingResolver
		if s.orch != nil {
			resolver = s.orch.pricingResolver
		}
		costUSD, costSrc := protocol.EstimateUsageCostWithResolver(harness, model, u, resolver)
		u.CostUSD = costUSD
		u.CostSource = costSrc
		completed.Usage = &u
	}
	return completed
}

func (s *sessionEventSink) recordTurnCompletedUsage(ctx context.Context, env protocol.EventEnvelope, turnID string, completed protocol.TurnCompletedPayload) {
	if s.orch == nil || s.orch.store == nil {
		return
	}
	// Skip immediately cancelled turns that produced no token/cost metrics.
	if completed.Usage == nil && strings.EqualFold(strings.TrimSpace(completed.StopReason), "cancelled") {
		return
	}

	// Detach from caller cancellation once turn.completed is already committed to
	// session_events so a concurrent turn/session cancel never drops usage rows.
	recordCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()

	harness := completed.Harness
	model := strings.TrimSpace(completed.Model)
	sessionTitle := ""
	projectID := s.ls.projectID
	projectName := ""

	if sess, err := s.orch.store.GetSession(recordCtx, s.ls.sessionID); err == nil {
		sessionTitle = sess.Title
		if projectID == "" {
			projectID = sess.ProjectID
		}
		if harness == "" {
			harness = sess.Harness
		}
		if model == "" {
			model = strings.TrimSpace(sess.Model)
		}
	}
	if projectID != "" {
		if proj, err := s.orch.store.GetProject(recordCtx, projectID); err == nil {
			projectName = proj.Name
		}
	}

	tid := strings.TrimSpace(completed.TurnID)
	if tid == "" {
		tid = strings.TrimSpace(turnID)
	}

	rec := store.UsageRecord{
		EventSeq:     env.Seq,
		SessionID:    s.ls.sessionID,
		TurnID:       tid,
		ProjectID:    projectID,
		ProjectName:  projectName,
		SessionTitle: sessionTitle,
		Harness:      harness,
		Model:        model,
		StopReason:   completed.StopReason,
		DurationMs:   completed.DurationMs,
		CreatedAt:    env.Timestamp,
	}
	if completed.Usage != nil {
		u := *completed.Usage
		rec.InputTokens = u.InputTokens
		rec.OutputTokens = u.OutputTokens
		rec.ReasoningTokens = u.ReasoningTokens
		rec.CachedTokens = u.CachedTokens
		rec.CacheWriteTokens = u.CacheWriteTokens
		rec.TotalTokens = protocol.EffectiveTotalTokens(harness, u)
		rec.CostUSD = u.CostUSD
		rec.CostSource = u.CostSource
	} else {
		rec.CostSource = protocol.UsageCostSourceUnknown
	}
	_ = s.orch.store.RecordUsage(recordCtx, rec)
}

func withOptionalTurnHarness(payload any, harness protocol.HarnessKind) (any, error) {
	if harness == "" {
		return payload, nil
	}
	switch p := payload.(type) {
	case protocol.TurnStartedPayload:
		if p.Harness == "" {
			p.Harness = harness
		}
		return p, nil
	case *protocol.TurnStartedPayload:
		if p == nil {
			return payload, nil
		}
		cp := *p
		if cp.Harness == "" {
			cp.Harness = harness
		}
		return cp, nil
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("daemon: marshal turn payload: %w", err)
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil {
		return payload, nil
	}
	if obj == nil {
		obj = make(map[string]json.RawMessage)
	}
	trimmed := strings.TrimSpace(string(obj["harness"]))
	if trimmed == "" || trimmed == `""` || trimmed == "null" {
		hBytes, err := json.Marshal(harness)
		if err != nil {
			return nil, err
		}
		obj["harness"] = json.RawMessage(hBytes)
	}
	merged, err := json.Marshal(obj)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(merged), nil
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
	dispatched := o.goBg(func() {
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
			Attachments: item.eventAttachments(),
			Action:      "dispatched",
			Position:    0,
		})
		if err == nil {
			o.hub.Publish(env)
		}
		_, startErr := o.startTurnOnLive(o.bgCtx, ls, protocol.StartTurnParams{
			SessionID:   ls.sessionID,
			Prompt:      item.prompt,
			Attachments: item.attachments,
		}, "", item.hopDepth, item.persistedAttachments, releaseOnce)
		if startErr != nil && o.bgCtx.Err() == nil {
			rpcErr, ok := toRPCError(startErr).(*protocol.RPCError)
			if !ok || rpcErr == nil {
				rpcErr = protocol.NewRPCError(protocol.CodeInternalError, protocol.ErrInternal, startErr.Error(), nil)
			}
			if errEnv, appErr := o.store.AppendEvent(o.bgCtx, ls.sessionID, "", protocol.EventSessionError, protocol.SessionErrorPayload{
				Error:       *rpcErr,
				Recoverable: true,
			}); appErr == nil {
				o.hub.Publish(errEnv)
			}
		}
	})
	if !dispatched {
		ls.mu.Lock()
		if ls.dispatchingCount > 0 {
			ls.dispatchingCount--
		}
		ls.mu.Unlock()
	}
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
