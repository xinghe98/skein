package client

import (
	"bytes"
	"context"
	cryptorand "crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	mathrand "math/rand/v2"
	"os"
	"runtime"
	"runtime/debug"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/internal/transport/pairmodel"
	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	defaultClientName           = "skein-client"
	defaultClientVersion        = "0.1.54"
	defaultWSSDialTimeout       = 4 * time.Second
	defaultResumePingTimeout    = 2 * time.Second
	relaxedResumePingTimeout    = 4 * time.Second
	maxAutoReconnectWait        = 15 * time.Second
	maxConcurrentReconnectDials = 2
	maxCatchupQueueEvents       = 2000
	maxCatchupQueueBytes        = 4 << 20
	reconnectDormantMin         = 30 * time.Second
	reconnectDormantSpan        = 30 * time.Second
	staleDialCancelGrace        = 250 * time.Millisecond
	defaultWSSCandidateStagger  = 150 * time.Millisecond
	defaultRelayHeadStart       = 1200 * time.Millisecond
	defaultRelayWarmHeadStart   = 400 * time.Millisecond
	staleConnectCancelGrace     = 5 * time.Second
	connectStepRPCTimeout       = 15 * time.Second
	connectReplayPageTimeout    = 20 * time.Second
	replayPageLimit             = 500
	backfillReplayLimit         = 500
	maxSeqGapRetries            = 3

	defaultLiveReorderGrace  = 200 * time.Millisecond
	defaultResumeLagGrace    = 350 * time.Millisecond
	heartbeatQuietLagWindow  = 5 * time.Second
	maxLiveReorderGap        = 64
	maxLiveReorderQueueLen   = 128
	syncProgressEmitInterval = 150 * time.Millisecond

	// Remote pairing management RPC methods (aligned with internal/daemon/router.go).
	MethodAuthPairInvite   = "auth.pair_invite"
	MethodAuthPairedList   = "auth.paired_list"
	MethodAuthPairedRevoke = "auth.paired_revoke"
)

// CreateWorktreeParams configures worktree creation via Pool.CreateWorktree.
// When Branch is omitted, skeind auto-generates an isolated skein/<hex> branch.
type CreateWorktreeParams struct {
	ProjectID   string `json:"project_id"`
	WorktreeDir string `json:"worktree_dir,omitempty"`
	Name        string `json:"name,omitempty"`
	Branch      string `json:"branch,omitempty"`
	BaseRef     string `json:"base_ref,omitempty"`
	BaseBranch  string `json:"base_branch,omitempty"`
	Path        string `json:"path,omitempty"`
}

// MergeWorktreeParams configures linear squash or rebase+ff merge via Pool.MergeWorktree.
type MergeWorktreeParams struct {
	ProjectID     string `json:"project_id,omitempty"`
	WorktreeID    string `json:"worktree_id,omitempty"`
	SourceBranch  string `json:"source_branch,omitempty"`
	TargetBranch  string `json:"target_branch,omitempty"`
	Strategy      string `json:"strategy"` // "squash" | "rebase_ff"
	CommitMessage string `json:"commit_message,omitempty"`
}

// HostRegistration configures credentials and optional initial pairing / cursor state
// when registering a host in Pool.
type HostRegistration struct {
	Host               protocol.HostInfo
	Token              string
	PendingOneTimeCode string
	PairingExpiresAt   time.Time
	InitialSeq         uint64
}

// PoolOptions customizes multi-host Pool dialers, identity metadata, and lifecycle hooks.
type PoolOptions struct {
	ClientName     string
	ClientVersion  string
	ClientPlatform string
	HomeDir        string
	LocalSpawnCmd  []string
	AutoSpawnLocal bool
	WSSDialTimeout time.Duration

	LocalDialer transport.Dialer
	SSHDialer   transport.Dialer
	WSSDialer   transport.Dialer
	RelayDialer transport.Dialer
	SSHOptions  transport.SSHOptions

	// DisableAutoReconnect disables exponential-backoff reconnection after unexpected disconnects.
	DisableAutoReconnect bool
	// ReconnectSchedule overrides the default backoff intervals (300ms -> 1s -> 2s -> 4s -> 15s).
	ReconnectSchedule []time.Duration
	// ResumePingTimeout overrides the liveness probe timeout used by ResumeConnections.
	// The zero value becomes defaultResumePingTimeout (2s). Ordinary resume widens that
	// default to 4s so a slow socket after screen-on is not declared dead. An explicit
	// shorter timeout (tests) is honored. Route-change resume keeps the configured value.
	ResumePingTimeout time.Duration
	// LiveReorderGrace overrides the default grace window (200ms) for absorbing transient
	// out-of-order live event bursts before escalating to PhaseSyncingSeq.
	// When 0, defaults to defaultLiveReorderGrace; when < 0, disables the grace window and
	// escalates immediately.
	LiveReorderGrace time.Duration
	// ResumeLagGrace overrides the default grace window (350ms) used by ResumeConnections
	// when live events were recently delivered before escalating a small seq lag to PhaseSyncingSeq.
	// When 0, defaults to defaultResumeLagGrace; when < 0, escalates immediately.
	ResumeLagGrace time.Duration

	OnEvent       func(hostID string, env protocol.EventEnvelope)
	OnPhaseChange func(state HostState)
	OnTokenIssued func(hostID string, accessToken string)
}

// MaxReconnectFailuresBeforeAlert is the number of consecutive failed automatic
// reconnect attempts before clients surface a persistent failure toast. Auto-reconnect
// continues retrying quietly in the background so recovery remains automatic.
const MaxReconnectFailuresBeforeAlert = 5

var defaultReconnectSchedule = []time.Duration{
	300 * time.Millisecond,
	1 * time.Second,
	2 * time.Second,
	4 * time.Second,
	15 * time.Second,
}

type hostEntry struct {
	state                  HostState
	token                  string
	pendingPairCode        string
	lastConsumedPairCode   string
	pairingExpiresAt       time.Time
	localLastSeq           uint64
	liveEpoch              uint64
	lastGoodWSSAddr        string
	lastLiveMode           protocol.TransportMode
	manualDisconnect       bool
	immediateNextReconnect bool
	reconnSeq              uint64
	reconnFailures         int
	reconnCancel           context.CancelFunc
	reconnWakeCh           chan struct{}
	activeDialID           uint64
	activeDialCancel       context.CancelFunc
	activeDialAborted      *atomic.Bool
	activeDialStartedAt    time.Time
	activeConnectStartedAt time.Time

	conn                   *RPCConn
	probeInFlight          bool
	probeConn              *RPCConn
	hydratingCount         int
	harnessesUpdatedOnConn bool
	rolesUpdatedOnConn     bool
	catchingUp             bool
	backfilling            bool
	lastEventAt            time.Time
	catchupQueue           []protocol.EventEnvelope
	catchupQueueBytes      int
	catchupOverflow        bool
	ptys                   map[string]*PTYConn

	// deliverMu serializes OnEvent callbacks per host across connectHost, backfillGap,
	// and handleNotification(NotifyEvent). Lock ordering: ALWAYS acquire deliverMu BEFORE
	// p.mu, unlock p.mu BEFORE invoking OnEvent, and unlock deliverMu BEFORE invoking
	// emitPhaseAndSubscribers / notifySubscribers or any RPC call.
	deliverMu *sync.Mutex

	reorderTimer       *time.Timer
	reorderGen         uint64
	resumeLagTimer     *time.Timer
	resumeLagGen       uint64
	resumeLagTargetSeq uint64
}

type hydrateSessionFlight struct {
	done chan struct{}
	err  error
}

type wireStartTurnParams struct {
	protocol.StartTurnParams
	ClientMsgID string `json:"client_msg_id,omitempty"`
}

type wireSteerTurnParams struct {
	protocol.SteerTurnParams
	ClientMsgID string `json:"client_msg_id,omitempty"`
}

// PoolUpdateSource classifies what triggered a Pool subscriber notification so
// downstream coalescers (e.g. mobile Bridge) can scope suppression per host and
// source without swallowing unrelated hosts or local RPC updates.
type PoolUpdateSource uint8

const (
	PoolUpdateGeneral PoolUpdateSource = iota
	PoolUpdatePhase
	PoolUpdateEvent
	PoolUpdateHydration
)

// Pool manages concurrent local, SSH, pinned WSS, and E2EE Relay connections across
// multiple skeind hosts, maintaining a unified reactive StateSnapshot.
type Pool struct {
	opts PoolOptions

	localDialer transport.Dialer
	sshDialer   transport.Dialer
	wssDialer   transport.Dialer
	relayDialer transport.Dialer

	mu                sync.RWMutex
	hostOrder         []string
	hosts             map[string]*hostEntry
	proj              *projectionStore
	hydratingSessions map[string]*hydrateSessionFlight

	subMu       sync.RWMutex
	nextSubID   atomic.Uint64
	subscribers map[uint64]func(string, PoolUpdateSource)

	bgCtx            context.Context
	bgCancel         context.CancelFunc
	closed           atomic.Bool
	reconnWG         sync.WaitGroup
	backfillWG       sync.WaitGroup
	probeWG          sync.WaitGroup
	dialSem          chan struct{}
	reconnectDormant atomic.Bool
}

// NewPool constructs a multi-host client Pool with all four zero-telemetry transport modes.
func NewPool(opts PoolOptions) *Pool {
	if strings.TrimSpace(opts.ClientName) == "" {
		opts.ClientName = defaultClientName
	}
	if strings.TrimSpace(opts.ClientVersion) == "" {
		opts.ClientVersion = defaultClientVersion
	}
	if strings.TrimSpace(opts.ClientPlatform) == "" {
		opts.ClientPlatform = runtime.GOOS + "/" + runtime.GOARCH
	}
	if opts.WSSDialTimeout <= 0 {
		opts.WSSDialTimeout = defaultWSSDialTimeout
	}
	if opts.ResumePingTimeout <= 0 {
		opts.ResumePingTimeout = defaultResumePingTimeout
	}

	localD := opts.LocalDialer
	if localD == nil {
		localD = transport.NewLocalDialer()
	}
	sshD := opts.SSHDialer
	if sshD == nil {
		sshD = transport.NewSSHDialer(opts.SSHOptions)
	}
	wssD := opts.WSSDialer
	if wssD == nil {
		wssD = transport.NewWSSDialer()
	}
	relayD := opts.RelayDialer
	if relayD == nil {
		relayD = transport.NewRelayDialer()
	}

	bgCtx, bgCancel := context.WithCancel(context.Background())
	proj := newProjectionStore()
	proj.mobileClient = isMobileClientPlatform(opts.ClientPlatform)

	return &Pool{
		opts:              opts,
		localDialer:       localD,
		sshDialer:         sshD,
		wssDialer:         wssD,
		relayDialer:       relayD,
		hosts:             make(map[string]*hostEntry),
		proj:              proj,
		hydratingSessions: make(map[string]*hydrateSessionFlight),
		subscribers:       make(map[uint64]func(string, PoolUpdateSource)),
		bgCtx:             bgCtx,
		bgCancel:          bgCancel,
		dialSem:           make(chan struct{}, maxConcurrentReconnectDials),
	}
}

// Subscribe registers fn to be invoked (outside internal locks) whenever projected
// host, session, timeline, diff, plan, or approval state changes.
func (p *Pool) Subscribe(fn func()) (unsubscribe func()) {
	if fn == nil {
		return func() {}
	}
	return p.SubscribeWithSource(func(string, PoolUpdateSource) {
		fn()
	})
}

// SubscribeWithSource registers fn to receive projection update notifications tagged
// with the originating hostID (when scoped to a host phase or event batch) and update
// source classification.
func (p *Pool) SubscribeWithSource(fn func(hostID string, source PoolUpdateSource)) (unsubscribe func()) {
	if fn == nil {
		return func() {}
	}
	id := p.nextSubID.Add(1)
	p.subMu.Lock()
	p.subscribers[id] = fn
	p.subMu.Unlock()

	var once sync.Once
	return func() {
		once.Do(func() {
			p.subMu.Lock()
			delete(p.subscribers, id)
			p.subMu.Unlock()
		})
	}
}

func (p *Pool) notifySubscribers() {
	p.notifySubscribersWithSource("", PoolUpdateGeneral)
}

func (p *Pool) isHostHydrating(hostID string) bool {
	trimmed := strings.TrimSpace(hostID)
	if trimmed == "" {
		return false
	}
	p.mu.RLock()
	e, ok := p.hosts[trimmed]
	hydrating := ok && e.hydratingCount > 0
	p.mu.RUnlock()
	return hydrating
}

func (p *Pool) notifyHostHydrationAware(hostID string) {
	if p.isHostHydrating(hostID) {
		p.notifySubscribersWithSource(strings.TrimSpace(hostID), PoolUpdateHydration)
		return
	}
	p.notifySubscribers()
}

func recoverBackgroundPanic(tag string) {
	if r := recover(); r != nil {
		_, _ = fmt.Fprintf(os.Stderr, "client: panic in %s: %v\n%s\n", tag, r, debug.Stack())
	}
}

// TrimMobileMemory evicts non-essential mobile caches (archived-only timelines,
// excess hydrated idle timelines beyond the 2 most recent, cached ActivitySummary
// projections, and completed/idle delta buffers) while preserving active running,
// waiting-approval, and background-active sessions.
func (p *Pool) TrimMobileMemory() {
	if p == nil {
		return
	}
	p.mu.Lock()
	if p.proj != nil {
		p.proj.trimMobileMemoryLocked()
	}
	p.mu.Unlock()
}

// FilterEvictedOrIncompleteSessions returns the subset of ids whose session is
// missing, has no timeline, has an empty stub timeline, or is marked incomplete.
func (p *Pool) FilterEvictedOrIncompleteSessions(ids []string) []string {
	if p == nil || len(ids) == 0 {
		return nil
	}
	var drop []string
	p.mu.RLock()
	if p.proj != nil {
		for _, id := range ids {
			sid := strings.TrimSpace(id)
			if sid == "" {
				drop = append(drop, id)
				continue
			}
			tl := p.proj.timelines[sid]
			if _, ok := p.proj.sessions[sid]; !ok || tl == nil || p.proj.isSessionTimelineIncompleteLocked(sid) || isTimelineHydratedBodyEmpty(tl) {
				drop = append(drop, id)
			}
		}
	}
	p.mu.RUnlock()
	return drop
}

func (p *Pool) notifySubscribersWithSource(hostID string, source PoolUpdateSource) {
	p.subMu.RLock()
	if len(p.subscribers) == 0 {
		p.subMu.RUnlock()
		return
	}
	fns := make([]func(string, PoolUpdateSource), 0, len(p.subscribers))
	for _, fn := range p.subscribers {
		fns = append(fns, fn)
	}
	p.subMu.RUnlock()

	for _, fn := range fns {
		fn(hostID, source)
	}
}

func (p *Pool) emitPhaseAndSubscribers(st HostState) {
	if p.opts.OnPhaseChange != nil {
		p.opts.OnPhaseChange(cloneHostState(st))
	}
	p.notifySubscribersWithSource(st.Host.ID, PoolUpdatePhase)
}

// Snapshot returns a race-free, deep-copied StateSnapshot across all hosts & sessions.
func (p *Pool) Snapshot() StateSnapshot {
	p.mu.RLock()
	hosts := p.collectHostStatesLocked()
	snap := p.proj.snapshot(hosts)
	p.mu.RUnlock()
	return snap
}

// SnapshotDelta returns a race-free StateSnapshot together with the current monotonic
// per-session revision map. When knownSessionRevs is nil, the returned StateSnapshot is
// identical to Snapshot(). When knownSessionRevs is non-nil, unchanged sessions skip deep
// timeline and session-diff cloning (and WorktreeFiles / SessionCommands are omitted so
// callers fetch them via WorktreeFilesForKeys / SessionCommands on demand).
func (p *Pool) SnapshotDelta(knownSessionRevs map[string]uint64) (StateSnapshot, map[string]uint64) {
	if p == nil {
		return StateSnapshot{}, map[string]uint64{}
	}
	p.mu.RLock()
	hosts := p.collectHostStatesLocked()
	snap, revs := p.proj.snapshotDelta(hosts, knownSessionRevs)
	p.mu.RUnlock()
	return snap, revs
}

// WorktreeFilesVersion returns the monotonic revision counter incremented whenever
// projected WorktreeFiles entries are added, replaced, or removed.
func (p *Pool) WorktreeFilesVersion() uint64 {
	if p == nil {
		return 0
	}
	p.mu.RLock()
	var rev uint64
	if p.proj != nil {
		rev = p.proj.worktreeFilesRev
	}
	p.mu.RUnlock()
	return rev
}

// WorktreeFilesForKeys returns a deduplicated fresh slice of projected file paths
// across the given worktree/project cache keys without cloning timelines or diffs.
func (p *Pool) WorktreeFilesForKeys(keys ...string) []string {
	if p == nil || len(keys) == 0 {
		return nil
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.proj == nil || len(p.proj.worktreeFiles) == 0 {
		return nil
	}

	seenKey := make(map[string]struct{}, len(keys))
	totalEst := 0
	lists := make([][]string, 0, len(keys))
	for _, raw := range keys {
		k := strings.TrimSpace(raw)
		if k == "" {
			continue
		}
		if _, dup := seenKey[k]; dup {
			continue
		}
		seenKey[k] = struct{}{}
		if files := p.proj.worktreeFiles[k]; len(files) > 0 {
			lists = append(lists, files)
			totalEst += len(files)
		}
	}
	if totalEst == 0 {
		return nil
	}
	seenFile := make(map[string]struct{}, totalEst)
	out := make([]string, 0, totalEst)
	for _, files := range lists {
		for _, fp := range files {
			if _, dup := seenFile[fp]; dup {
				continue
			}
			seenFile[fp] = struct{}{}
			out = append(out, fp)
		}
	}
	return out
}

// SessionCommands returns cloned slash commands projected for sessionID without
// cloning any other pool state.
func (p *Pool) SessionCommands(sessionID string) []protocol.SlashCommand {
	if p == nil {
		return nil
	}
	sid := strings.TrimSpace(sessionID)
	if sid == "" {
		return nil
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.proj == nil {
		return nil
	}
	cmds, ok := p.proj.sessionCommands[sid]
	if !ok {
		return nil
	}
	return cloneSlashCommands(cmds)
}

// ProjectSessions returns cloned projected sessions matching projectID (or all
// projected sessions when projectID is empty), ordered by UpdatedAt desc.
func (p *Pool) ProjectSessions(projectID string) []protocol.Session {
	if p == nil {
		return nil
	}
	pid := strings.TrimSpace(projectID)
	p.mu.RLock()
	if p.proj == nil || len(p.proj.sessions) == 0 {
		p.mu.RUnlock()
		return nil
	}
	out := make([]protocol.Session, 0, len(p.proj.sessions))
	for _, sess := range p.proj.sessions {
		if pid != "" && strings.TrimSpace(sess.ProjectID) != pid {
			continue
		}
		out = append(out, cloneSession(sess))
	}
	p.mu.RUnlock()
	sortSessionsByUpdatedDesc(out)
	return out
}

// ProjectWorktrees returns cloned projected worktrees for projectID (or across all
// projects when projectID is empty) without cloning timelines or diffs.
func (p *Pool) ProjectWorktrees(projectID string) []protocol.WorktreeInfo {
	if p == nil {
		return nil
	}
	pid := strings.TrimSpace(projectID)
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.proj == nil || len(p.proj.worktrees) == 0 {
		return nil
	}
	if pid != "" {
		list, ok := p.proj.worktrees[pid]
		if !ok {
			return nil
		}
		return cloneNonNilSlice(list)
	}
	var out []protocol.WorktreeInfo
	for _, list := range p.proj.worktrees {
		out = append(out, list...)
	}
	return out
}

// ProjectBranches returns cloned projected Git branches for projectID and whether
// branches have been hydrated for that project.
func (p *Pool) ProjectBranches(projectID string) ([]protocol.BranchRef, bool) {
	if p == nil {
		return nil, false
	}
	pid := strings.TrimSpace(projectID)
	if pid == "" {
		return nil, false
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.proj == nil {
		return nil, false
	}
	list, ok := p.proj.branches[pid]
	if !ok {
		return nil, false
	}
	return cloneNonNilSlice(list), true
}

// PeerPresences returns a cloned map of projected PeerPresence entries without
// cloning timelines or diffs.
func (p *Pool) PeerPresences() map[string]protocol.PeerPresence {
	if p == nil {
		return nil
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.proj == nil || len(p.proj.peerPresences) == 0 {
		return map[string]protocol.PeerPresence{}
	}
	out := make(map[string]protocol.PeerPresence, len(p.proj.peerPresences))
	for sid, pres := range p.proj.peerPresences {
		out[sid] = clonePeerPresence(pres)
	}
	return out
}

func canonicalPoolWorktreeKey(projectID, worktreeID string, wts []protocol.WorktreeInfo) string {
	trimmed := strings.TrimSpace(worktreeID)
	if trimmed == "" {
		return "main:" + projectID
	}
	for _, wt := range wts {
		if wt.ID == trimmed && wt.IsMain {
			return "main:" + projectID
		}
	}
	return "wt:" + trimmed
}

// WorktreeSessionCounts counts non-archived sessions bound to worktreeID (and how many
// are effectively running) under a read lock without cloning any pool state. When
// worktreeID is registered as a project's main worktree, sessions on that project with
// an empty WorktreeID (default main checkout) are included in the canonical count.
func (p *Pool) WorktreeSessionCounts(worktreeID string) (total int, running int) {
	if p == nil {
		return 0, 0
	}
	wtID := strings.TrimSpace(worktreeID)
	if wtID == "" {
		return 0, 0
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.proj == nil || len(p.proj.sessions) == 0 {
		return 0, 0
	}
	mainProjID := ""
	for projID, list := range p.proj.worktrees {
		for _, wt := range list {
			if wt.ID == wtID && wt.IsMain {
				mainProjID = strings.TrimSpace(projID)
				break
			}
		}
		if mainProjID != "" {
			break
		}
	}
	for sid, sess := range p.proj.sessions {
		if sess.Archived || sess.Ephemeral {
			continue
		}
		sessWT := strings.TrimSpace(sess.WorktreeID)
		matches := sessWT == wtID || (mainProjID != "" && sessWT == "" && strings.TrimSpace(sess.ProjectID) == mainProjID)
		if !matches {
			continue
		}
		total++
		if p.proj.isSessionEffectivelyRunningLocked(sid, sess, p.proj.timelines[sid]) {
			running++
		}
	}
	return total, running
}

// ProjectWorktreeSessionCounts counts non-archived sessions within projectID sharing the
// canonical checkout bucket of worktreeID (unifying empty WorktreeID and the project's
// IsMain worktree) and reports whether the pool currently holds any projected sessions.
func (p *Pool) ProjectWorktreeSessionCounts(projectID, worktreeID string) (total int, running int, hasSessions bool) {
	if p == nil {
		return 0, 0, false
	}
	pid := strings.TrimSpace(projectID)
	wtID := strings.TrimSpace(worktreeID)
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.proj == nil || len(p.proj.sessions) == 0 {
		return 0, 0, false
	}
	hasSessions = true
	if pid == "" && wtID == "" {
		return 0, 0, hasSessions
	}
	wts := p.proj.worktrees[pid]
	targetKey := canonicalPoolWorktreeKey(pid, wtID, wts)
	for sid, sess := range p.proj.sessions {
		if sess.Archived || sess.Ephemeral {
			continue
		}
		sessProjID := sess.ProjectID
		if sessProjID == "" {
			sessProjID = "proj-" + sess.HostID
		}
		if pid != "" && sessProjID != pid {
			continue
		}
		if canonicalPoolWorktreeKey(sessProjID, sess.WorktreeID, wts) == targetKey {
			total++
			if p.proj.isSessionEffectivelyRunningLocked(sid, sess, p.proj.timelines[sid]) {
				running++
			}
		}
	}
	return total, running, hasSessions
}

// AllApprovals returns a flattened, chronologically ordered slice of all pending
// ApprovalRequest entries without cloning timelines, diffs, or session transcripts.
func (p *Pool) AllApprovals() []protocol.ApprovalRequest {
	if p == nil {
		return nil
	}
	p.mu.RLock()
	if p.proj == nil || len(p.proj.approvals) == 0 {
		p.mu.RUnlock()
		return nil
	}
	var all []protocol.ApprovalRequest
	for _, list := range p.proj.approvals {
		for _, req := range list {
			all = append(all, cloneApprovalRequest(req))
		}
	}
	p.mu.RUnlock()
	sort.Slice(all, func(i, j int) bool {
		if all[i].CreatedAt.Equal(all[j].CreatedAt) {
			return all[i].ApprovalID < all[j].ApprovalID
		}
		return all[i].CreatedAt.Before(all[j].CreatedAt)
	})
	return all
}

// SessionActivitySummary returns the cached, cloned ActivitySummary for sessionID
// without cloning any other session's timeline or diffs.
func (p *Pool) SessionActivitySummary(sessionID string) ActivitySummary {
	if p == nil {
		return ActivitySummary{}
	}
	sid := strings.TrimSpace(sessionID)
	if sid == "" {
		return ActivitySummary{}
	}
	p.mu.RLock()
	if p.proj == nil {
		p.mu.RUnlock()
		return ActivitySummary{}
	}
	tl := p.proj.timelines[sid]
	if tl == nil {
		p.mu.RUnlock()
		return ActivitySummary{}
	}
	sum := p.proj.cachedActivitySummary(sid, tl)
	p.mu.RUnlock()
	if sum == nil {
		return ActivitySummary{}
	}
	return *sum
}

// BuildInterleavedTimeline builds the canonical TimelineRenderItem list for sessionID
// by cloning only that session's timeline, metadata, and diff under a short read lock.
func (p *Pool) BuildInterleavedTimeline(sessionID string) []TimelineRenderItem {
	if p == nil {
		return []TimelineRenderItem{}
	}
	sid := strings.TrimSpace(sessionID)
	if sid == "" {
		return []TimelineRenderItem{}
	}
	p.mu.RLock()
	if p.proj == nil {
		p.mu.RUnlock()
		return []TimelineRenderItem{}
	}
	tl := p.proj.timelines[sid]
	if tl == nil {
		p.mu.RUnlock()
		return []TimelineRenderItem{}
	}
	tlCopy := cloneTimelineWithoutActivity(tl)
	p.proj.applyProjectedTimelineStateLocked(sid, tlCopy)
	sess, hasSess := p.proj.sessions[sid]
	isGit := !hasSess || p.proj.projectIsGitLocked(sess.ProjectID)
	var diffPtr *protocol.DiffUpdatedPayload
	if isGit {
		if d, ok := p.proj.diffs[sid]; ok {
			cp := cloneDiffPayload(d)
			diffPtr = &cp
		} else if hasSess && strings.TrimSpace(sess.WorktreeID) != "" {
			if d, ok := p.proj.diffForWorktreeLocked(sess.WorktreeID); ok {
				cp := cloneDiffPayload(d)
				diffPtr = &cp
			}
		}
	}
	p.mu.RUnlock()

	return BuildInterleavedTimeline(
		tlCopy,
		sess.Harness,
		diffPtr,
		hasSess && sess.Status == protocol.SessionRunning,
	)
}

// GroupedSessions classifies projected sessions using a lightweight metadata-only
// projection without cloning full message/thought/diff payloads.
func (p *Pool) GroupedSessions(mode SidebarGroupMode, sortOrder SidebarSortOrder, query string) []SidebarGroup {
	normMode := NormalizeSidebarGroupMode(string(mode))
	normSort := NormalizeSidebarSortOrder(string(sortOrder))
	if p == nil {
		return GroupSessions(StateSnapshot{}, normMode, normSort, query)
	}
	p.mu.RLock()
	hosts := p.collectHostStatesLocked()
	lightSnap := p.proj.lightweightSnapshotForGrouping(hosts, normMode)
	p.mu.RUnlock()
	return GroupSessions(lightSnap, normMode, normSort, query)
}

// ComputeLiveActivityState computes the unified iOS ActivityKit / Android Live Updates
// snapshot from a lightweight projection without cloning idle timelines or diffs.
func (p *Pool) ComputeLiveActivityState() LiveActivitySnapshot {
	if p == nil {
		return ComputeLiveActivityState(StateSnapshot{})
	}
	p.mu.RLock()
	hosts := p.collectHostStatesLocked()
	lightSnap := p.proj.lightweightSnapshotForLiveActivity(hosts)
	p.mu.RUnlock()
	return ComputeLiveActivityState(lightSnap)
}

// BuildAttentionBuckets classifies active sessions into attention buckets from a
// lightweight projection without cloning timelines or unified diff patches.
func (p *Pool) BuildAttentionBuckets() AttentionBuckets {
	if p == nil {
		return BuildAttentionBuckets(StateSnapshot{})
	}
	p.mu.RLock()
	hosts := p.collectHostStatesLocked()
	lightSnap := p.proj.lightweightSnapshotForAttention(hosts)
	p.mu.RUnlock()
	return BuildAttentionBuckets(lightSnap)
}

// SessionPanelState returns the latest diff and plan payloads for sessionID
// (falling back to worktreeID for diffs) without deep-copying the full pool snapshot.
func (p *Pool) SessionPanelState(sessionID, worktreeID string) (diff protocol.DiffUpdatedPayload, hasDiff bool, plan []protocol.PlanStep, hasPlan bool) {
	if p == nil {
		return protocol.DiffUpdatedPayload{}, false, nil, false
	}
	sid := strings.TrimSpace(sessionID)
	wtID := strings.TrimSpace(worktreeID)

	p.mu.RLock()
	defer p.mu.RUnlock()

	if p.proj == nil {
		return protocol.DiffUpdatedPayload{}, false, nil, false
	}

	isGit := true
	if sid != "" && !p.proj.sessionIsGitLocked(sid) {
		isGit = false
	} else if sid == "" && wtID != "" && !p.proj.worktreeIsGitLocked(wtID) {
		isGit = false
	}
	if isGit {
		if sid != "" {
			if d, ok := p.proj.diffs[sid]; ok {
				diff = cloneDiffPayload(d)
				hasDiff = true
			}
		}
		if !hasDiff && wtID != "" {
			if d, ok := p.proj.diffs[wtID]; ok {
				diff = cloneDiffPayload(d)
				hasDiff = true
			} else {
				for _, d := range p.proj.diffs {
					if d.WorktreeID == wtID {
						diff = cloneDiffPayload(d)
						hasDiff = true
						break
					}
				}
			}
		}
	}
	if sid != "" {
		if steps, ok := p.proj.plans[sid]; ok {
			plan = cloneNonNilSlice(steps)
			hasPlan = true
		}
	}
	return diff, hasDiff, plan, hasPlan
}

// Hosts returns the ordered slice of HostState entries currently registered.
func (p *Pool) Hosts() []HostState {
	p.mu.RLock()
	hosts := p.collectHostStatesLocked()
	out := make([]HostState, len(hosts))
	for i, hs := range hosts {
		out[i] = cloneHostState(hs)
	}
	p.mu.RUnlock()
	return out
}

// HostState returns the current HostState for hostID.
func (p *Pool) HostState(hostID string) (HostState, bool) {
	p.mu.RLock()
	entry, ok := p.hosts[hostID]
	var st HostState
	if ok {
		st = cloneHostState(entry.state)
	}
	p.mu.RUnlock()
	return st, ok
}

// IsSyncing reports whether hostID is currently replaying missed events (`PhaseSyncingSeq`).
// UI components MUST disable `[y]/[a]/[d]` approval actions while IsSyncing returns true (P1-6).
func (p *Pool) IsSyncing(hostID string) bool {
	p.mu.RLock()
	entry, ok := p.hosts[hostID]
	syncing := ok && entry.state.Phase == PhaseSyncingSeq
	p.mu.RUnlock()
	return syncing
}

// NeedsSessionTimelineBackfill reports whether sessionID requires historical or
// incremental events.replay hydration to project a complete timeline.
func (p *Pool) NeedsSessionTimelineBackfill(sessionID string) bool {
	if p == nil {
		return false
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.proj == nil {
		return false
	}
	return p.proj.needsSessionTimelineBackfill(sessionID)
}

// IsSessionTimelineBackfilled reports whether sessionID has completed full
// per-session history backfill (including explicitly inspected archived sessions).
func (p *Pool) IsSessionTimelineBackfilled(sessionID string) bool {
	if p == nil {
		return false
	}
	sid := strings.TrimSpace(sessionID)
	if sid == "" {
		return false
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.proj == nil {
		return false
	}
	return p.proj.sessionBackfilled[sid]
}

// HasIncompleteSessionTimelines reports whether any non-archived session on hostID
// currently has an incomplete projected timeline.
func (p *Pool) HasIncompleteSessionTimelines(hostID string) bool {
	if p == nil {
		return false
	}
	trimmedHostID := strings.TrimSpace(hostID)
	if trimmedHostID == "" {
		return false
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.proj == nil {
		return false
	}
	for sid, sess := range p.proj.sessions {
		if sess.HostID != trimmedHostID || sess.Archived || sess.Ephemeral {
			continue
		}
		if p.proj.isSessionTimelineIncompleteLocked(sid) {
			return true
		}
	}
	return false
}

// PendingOneTimeCode returns any unredeemed pairing code stored for hostID.
func (p *Pool) PendingOneTimeCode(hostID string) string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if entry, ok := p.hosts[hostID]; ok {
		return entry.pendingPairCode
	}
	return ""
}

// PendingPairingExpiresAt returns the expiration timestamp for a pending pairing code on hostID.
func (p *Pool) PendingPairingExpiresAt(hostID string) time.Time {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if entry, ok := p.hosts[hostID]; ok {
		return entry.pairingExpiresAt
	}
	return time.Time{}
}

// AddHost registers or updates a host endpoint with a bearer token.
func (p *Pool) AddHost(host protocol.HostInfo, token string) error {
	return p.RegisterHost(HostRegistration{
		Host:  host,
		Token: token,
	})
}

// RegisterHost registers or updates a host in the pool without dialing immediately.
func (p *Pool) RegisterHost(reg HostRegistration) error {
	host := reg.Host
	host.ID = strings.TrimSpace(host.ID)
	if host.ID == "" {
		return protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "host id must not be empty", nil)
	}
	if !host.Mode.Valid() {
		return protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			fmt.Sprintf("unsupported transport mode %q", host.Mode),
			map[string]any{"mode": string(host.Mode)},
		)
	}
	if strings.TrimSpace(host.Name) == "" {
		host.Name = host.ID
	}
	host.Address = strings.TrimSpace(host.Address)
	host.AddressCandidates = mergeAddressCandidates(host.Address, host.AddressCandidates)

	p.mu.Lock()
	entry, exists := p.hosts[host.ID]
	if !exists {
		host.Connected = false
		entry = &hostEntry{
			state: HostState{
				Host:          host,
				ActiveMode:    host.Mode,
				Phase:         PhaseDisconnected,
				SyncLocalSeq:  reg.InitialSeq,
				SyncTargetSeq: reg.InitialSeq,
			},
			token:            strings.TrimSpace(reg.Token),
			pendingPairCode:  strings.TrimSpace(reg.PendingOneTimeCode),
			pairingExpiresAt: reg.PairingExpiresAt,
			localLastSeq:     reg.InitialSeq,
			ptys:             make(map[string]*PTYConn),
			deliverMu:        &sync.Mutex{},
		}
		p.hosts[host.ID] = entry
		p.hostOrder = append(p.hostOrder, host.ID)
	} else {
		ensureDeliverMuLocked(entry)
		prevHost := entry.state.Host
		samePin := strings.EqualFold(strings.TrimSpace(host.CertFingerprintSHA256), strings.TrimSpace(prevHost.CertFingerprintSHA256))
		host.Connected = prevHost.Connected
		if host.DaemonVersion == "" {
			host.DaemonVersion = prevHost.DaemonVersion
		}
		if len(host.AddressCandidates) == 0 && host.Mode == prevHost.Mode && samePin && len(prevHost.AddressCandidates) > 0 {
			host.AddressCandidates = mergeAddressCandidates(host.Address, prevHost.AddressCandidates)
		}
		if !samePin || host.Mode != prevHost.Mode {
			entry.lastGoodWSSAddr = ""
		}
		entry.state.Host = host
		if entry.conn == nil {
			entry.state.ActiveMode = host.Mode
		}
		incomingTok := strings.TrimSpace(reg.Token)
		incomingCode := strings.TrimSpace(reg.PendingOneTimeCode)
		if incomingTok != "" {
			entry.token = incomingTok
			if incomingCode == "" {
				entry.pendingPairCode = ""
				entry.pairingExpiresAt = time.Time{}
			}
		}
		if incomingCode != "" {
			if entry.lastConsumedPairCode != "" &&
				strings.EqualFold(entry.lastConsumedPairCode, incomingCode) &&
				entry.token != "" &&
				samePin {
				// This exact one-time code was already redeemed by this Pool (e.g. a
				// transient sync/network failure occurred after auth.pair succeeded).
				// Reuse the already-issued bearer token instead of re-sending the
				// consumed single-use code (which would fail with ERR_PAIRING_EXPIRED).
				entry.pendingPairCode = ""
				entry.pairingExpiresAt = time.Time{}
			} else {
				entry.pendingPairCode = incomingCode
				entry.pairingExpiresAt = reg.PairingExpiresAt
			}
		}
		if reg.InitialSeq > entry.localLastSeq {
			entry.localLastSeq = reg.InitialSeq
			entry.state.SyncLocalSeq = reg.InitialSeq
		}
	}
	st := cloneHostState(entry.state)
	p.mu.Unlock()

	p.notifySubscribers()
	_ = st
	return nil
}

// RegisterPairingBundle validates and registers a PairingBundle (supporting both direct WSS
// and E2EE Relay fallback) along with its one-time code for exchange on ConnectHost.
func (p *Pool) RegisterPairingBundle(bundle protocol.PairingBundle) (protocol.HostInfo, error) {
	if bundle.SchemaVersion != protocol.SchemaVersion {
		return protocol.HostInfo{}, errors.New("client: unsupported pairing schema_version")
	}
	hostName := strings.TrimSpace(bundle.HostName)
	wssURL := strings.TrimSpace(bundle.WSSURL)
	var relayURL, relayRouteID string
	if bundle.Relay != nil {
		relayURL = strings.TrimSpace(bundle.Relay.RelayURL)
		relayRouteID = strings.TrimSpace(bundle.Relay.RouteID)
	}
	hasRelay := bundle.Relay != nil && relayURL != "" && relayRouteID != ""
	if hostName == "" || (wssURL == "" && !hasRelay) {
		return protocol.HostInfo{}, errors.New("client: pairing bundle requires wss_url or relay endpoint")
	}

	mode := protocol.TransportWSS
	addr := wssURL
	if addr == "" && hasRelay {
		mode = protocol.TransportRelay
		addr = relayURL
	}

	var addrCandidates []string
	if mode == protocol.TransportWSS {
		addrCandidates = mergeAddressCandidates(addr, bundle.WSSCandidates)
	}

	host := protocol.HostInfo{
		ID:                    "host-" + hostName,
		Name:                  hostName,
		Mode:                  mode,
		Address:               addr,
		AddressCandidates:     addrCandidates,
		CertFingerprintSHA256: strings.TrimSpace(bundle.CertFingerprintSHA256),
		ZeroTelemetry:         true,
	}
	if hasRelay {
		host.RelayURL = relayURL
		host.RelayRouteID = relayRouteID
		host.HostPublicKeyX25519 = strings.TrimSpace(bundle.Relay.HostPublicKeyX25519)
	}

	if err := p.RegisterHost(HostRegistration{
		Host:               host,
		PendingOneTimeCode: bundle.OneTimeCode,
		PairingExpiresAt:   bundle.ExpiresAt,
	}); err != nil {
		return protocol.HostInfo{}, err
	}
	return host, nil
}

// ConnectLocal discovers (or auto-spawns) the local loopback skeind, registers it as
// "host-local", and completes handshake + event subscription.
func (p *Pool) ConnectLocal(ctx context.Context, homeDir string, autoSpawn bool, spawnCmd []string) (HostState, error) {
	if strings.TrimSpace(homeDir) == "" {
		homeDir = p.opts.HomeDir
	}
	if len(spawnCmd) == 0 {
		spawnCmd = p.opts.LocalSpawnCmd
	}
	ep, err := ensureLocalDaemonWithPolicy(ctx, homeDir, autoSpawn, spawnCmd)
	if err != nil {
		return HostState{}, err
	}

	addr := strings.TrimSpace(ep.WSURL)
	if addr == "" {
		addr = strings.TrimSpace(ep.ListenAddr)
	}
	host := protocol.HostInfo{
		ID:            "host-local",
		Name:          "local",
		Mode:          protocol.TransportLocal,
		Address:       addr,
		DaemonVersion: ep.DaemonVersion,
		ZeroTelemetry: true,
	}
	if err := p.RegisterHost(HostRegistration{
		Host:  host,
		Token: ep.Token,
	}); err != nil {
		return HostState{}, err
	}
	if err := p.ConnectHost(ctx, host.ID); err != nil {
		st, _ := p.HostState(host.ID)
		return st, err
	}
	st, _ := p.HostState(host.ID)
	return st, nil
}

// ConnectHost establishes a transport connection to hostID, enforces TLS/E2EE security
// gates on fallback, performs optional one-time pairing exchange, runs auth.handshake,
// catches up missed events via paginated events.replay (`PhaseSyncingSeq`), and enters `PhaseLive`.
func (p *Pool) ConnectHost(ctx context.Context, hostID string) error {
	return p.connectHost(ctx, hostID, false)
}

func (p *Pool) connectHost(ctx context.Context, hostID string, fromAutoReconnect bool) error {
	p.mu.Lock()
	entry, ok := p.hosts[hostID]
	if !ok {
		p.mu.Unlock()
		return protocol.NewRPCError(protocol.CodeNotFound, protocol.ErrInvalidParams, "unknown host", map[string]any{"host_id": hostID})
	}
	if fromAutoReconnect && (entry.manualDisconnect || p.closed.Load() || ctx.Err() != nil) {
		p.mu.Unlock()
		return context.Canceled
	}
	if !fromAutoReconnect {
		entry.manualDisconnect = false
		entry.reconnFailures = 0
		entry.state.ReconnectFailures = 0
		p.cancelReconnectLocked(entry)
	}
	prevConn := entry.conn
	entry.conn = nil
	entry.probeInFlight = false
	entry.probeConn = nil
	prevDialCancel := entry.activeDialCancel
	prevDialAborted := entry.activeDialAborted
	if prevDialAborted != nil {
		prevDialAborted.Store(true)
	}
	dialCtx, dialCancel := context.WithCancel(ctx)
	dialAborted := &atomic.Bool{}
	entry.activeDialID++
	dialID := entry.activeDialID
	entry.activeDialCancel = dialCancel
	entry.activeDialAborted = dialAborted
	entry.activeDialStartedAt = time.Now()
	entry.activeConnectStartedAt = time.Time{}
	entry.immediateNextReconnect = false
	entry.catchingUp = false
	entry.backfilling = false
	entry.lastEventAt = time.Time{}
	clearCatchupQueueLocked(entry)
	p.cancelReorderTimerLocked(entry)
	p.cancelResumeLagTimerLocked(entry)

	host := entry.state.Host
	host.AddressCandidates = slices.Clone(entry.state.Host.AddressCandidates)
	token := entry.token
	pendingCode := entry.pendingPairCode
	localLastSeq := entry.localLastSeq
	lastGoodWSSAddr := entry.lastGoodWSSAddr
	lastLiveMode := entry.lastLiveMode

	initialPhase := connectingPhaseForMode(host.Mode)
	entry.state.ActiveMode = host.Mode
	entry.state.Phase = initialPhase
	entry.state.Host.Connected = false
	entry.state.LastError = nil
	initState := cloneHostState(entry.state)
	p.mu.Unlock()

	if prevDialCancel != nil {
		prevDialCancel()
	}
	if prevConn != nil {
		_ = prevConn.CloseNow()
	}

	p.emitPhaseAndSubscribers(initState)

	// CRITICAL PAIRING FIX: When exchanging a one-time pairing code, NEVER send an
	// existing/possibly-revoked bearer token in the HTTP Upgrade Authorization header
	// (skeind rejects invalid Upgrade headers with HTTP 401 before auth.pair can run).
	dialToken := token
	if pendingCode != "" {
		dialToken = ""
	}
	stream, activeMode, dialedAddr, dialErr := p.dialWithSecurityGate(dialCtx, host, dialToken, lastGoodWSSAddr, lastLiveMode)
	dialCancel()

	p.mu.Lock()
	if cur, ok := p.hosts[hostID]; ok && cur.activeDialID == dialID {
		cur.activeDialCancel = nil
		cur.activeDialAborted = nil
		cur.activeDialStartedAt = time.Time{}
	}
	p.mu.Unlock()

	if dialErr != nil {
		if dialAborted.Load() {
			return context.Canceled
		}
		p.mu.RLock()
		superseded := false
		if cur, ok := p.hosts[hostID]; ok && (cur.activeDialID != dialID || cur.conn != nil) {
			superseded = true
		}
		p.mu.RUnlock()
		if superseded {
			return dialErr
		}
		rpcErr := normalizeSecurityOrTransportError(host, dialErr)
		p.failHostConnection(hostID, nil, rpcErr, fromAutoReconnect)
		return dialErr
	}

	var rpcConn *RPCConn
	rpcConn = NewRPCConn(
		stream,
		func(method string, params json.RawMessage) {
			p.handleNotification(hostID, rpcConn, method, params)
		},
		func(err error) {
			p.handleUnexpectedDisconnect(hostID, rpcConn, err)
		},
	)

	p.mu.Lock()
	currentEntry, stillExists := p.hosts[hostID]
	if !stillExists {
		p.mu.Unlock()
		_ = rpcConn.CloseNow()
		return errors.New("client: host removed during connect")
	}
	if dialAborted.Load() || currentEntry.activeDialID != dialID || currentEntry.manualDisconnect || p.closed.Load() || ctx.Err() != nil {
		p.mu.Unlock()
		_ = rpcConn.CloseNow()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return context.Canceled
	}
	currentEntry.conn = rpcConn
	currentEntry.probeInFlight = false
	currentEntry.probeConn = nil
	currentEntry.activeConnectStartedAt = time.Now()
	currentEntry.harnessesUpdatedOnConn = false
	currentEntry.rolesUpdatedOnConn = false
	currentEntry.state.ActiveMode = activeMode
	currentEntry.catchingUp = true
	currentEntry.backfilling = false
	currentEntry.catchupQueue = nil
	currentEntry.catchupQueueBytes = 0
	currentEntry.catchupOverflow = false
	p.cancelReorderTimerLocked(currentEntry)
	p.cancelResumeLagTimerLocked(currentEntry)
	deliverMu := ensureDeliverMuLocked(currentEntry)
	p.mu.Unlock()

	// Step 1: Exchange pending one-time pairing code via auth.pair if present.
	if pendingCode != "" {
		pairCtx, pairCancel := context.WithTimeout(ctx, connectStepRPCTimeout)
		var pairResp protocol.PairExchangeResponse
		err := rpcConn.Call(pairCtx, protocol.MethodAuthPair, protocol.PairExchangeRequest{
			ClientName:            p.opts.ClientName,
			ClientPlatform:        p.opts.ClientPlatform,
			OneTimeCode:           pendingCode,
			CertFingerprintSHA256: host.CertFingerprintSHA256,
		}, &pairResp)
		pairCancel()
		if err != nil {
			_ = rpcConn.CloseNow()
			p.failHostConnection(hostID, rpcConn, normalizeSecurityOrTransportError(host, err), fromAutoReconnect)
			return err
		}

		token = strings.TrimSpace(pairResp.AccessToken)
		p.mu.Lock()
		if e, ok := p.hosts[hostID]; ok {
			e.token = token
			e.lastConsumedPairCode = pendingCode
			e.pendingPairCode = ""
			e.pairingExpiresAt = time.Time{}
			if pairResp.DaemonVersion != "" {
				e.state.Host.DaemonVersion = pairResp.DaemonVersion
			}
		}
		p.mu.Unlock()

		if p.opts.OnTokenIssued != nil && token != "" {
			p.opts.OnTokenIssued(hostID, token)
		}
	}

	// Step 2: Authenticate connection and discover server CurrentSeq via auth.handshake.
	hsCtx, hsCancel := context.WithTimeout(ctx, connectStepRPCTimeout)
	var hsResp protocol.AuthHandshakeResponse
	hsErr := rpcConn.Call(hsCtx, protocol.MethodAuthHandshake, protocol.AuthHandshakeRequest{
		Token:         token,
		ClientName:    p.opts.ClientName,
		ClientVersion: p.opts.ClientVersion,
		SchemaVersion: protocol.SchemaVersion,
		AfterSeq:      localLastSeq,
	}, &hsResp)
	hsCancel()
	if hsErr != nil {
		_ = rpcConn.CloseNow()
		p.failHostConnection(hostID, rpcConn, normalizeSecurityOrTransportError(host, hsErr), fromAutoReconnect)
		return hsErr
	}

	p.mu.Lock()
	if e, ok := p.hosts[hostID]; ok && e.conn == rpcConn {
		if hsResp.DaemonVersion != "" {
			e.state.Host.DaemonVersion = hsResp.DaemonVersion
		}
		if len(hsResp.WSSCandidates) > 0 && (e.state.Host.Mode == protocol.TransportWSS || e.state.Host.Mode == protocol.TransportRelay) {
			e.state.Host.AddressCandidates = mergeAddressCandidates(e.state.Host.Address, hsResp.WSSCandidates)
		}
		e.state.Host.ZeroTelemetry = hsResp.ZeroTelemetry
		if !e.harnessesUpdatedOnConn || len(e.state.Harnesses) == 0 {
			e.state.Harnesses = cloneHarnesses(hsResp.Harnesses)
		}
		// Cursor reset safety valve: when the remote skeind store was rebuilt and its
		// CurrentSeq regressed below our local cursor, reset local cursor & stale
		// replay queue back to 0 so catch-up replays cleanly instead of deadlocking
		// or dropping future events with Seq <= stale localLastSeq.
		if hsResp.CurrentSeq < localLastSeq {
			localLastSeq = 0
			e.localLastSeq = 0
			clearCatchupQueueLocked(e)
			e.backfilling = false
			e.lastEventAt = time.Time{}
			p.cancelReorderTimerLocked(e)
			p.cancelResumeLagTimerLocked(e)
			for sid, sess := range p.proj.sessions {
				if sess.HostID != hostID {
					continue
				}
				if sess.LastSeq > hsResp.CurrentSeq {
					sess.LastSeq = 0
					p.proj.sessions[sid] = sess
					p.proj.resetSessionSyncState(sid)
					p.proj.bumpSessionRev(sid)
				} else if p.proj.sessionStatusSeq[sid] > hsResp.CurrentSeq || p.proj.sessionBackfillCursor[sid] > hsResp.CurrentSeq {
					p.proj.resetSessionSyncState(sid)
					p.proj.bumpSessionRev(sid)
				}
			}
		}
		e.state.SyncLocalSeq = localLastSeq
		e.state.SyncTargetSeq = hsResp.CurrentSeq
	}
	p.mu.Unlock()

	// Step 3: Gapless paginated after_seq catch-up (`PhaseSyncingSeq`) when behind server cursor.
	targetSeq := hsResp.CurrentSeq
	if localLastSeq < targetSeq {
		p.mu.Lock()
		var syncState HostState
		if e, ok := p.hosts[hostID]; ok && e.conn == rpcConn {
			e.state.Phase = PhaseSyncingSeq
			e.state.SyncLocalSeq = localLastSeq
			e.state.SyncTargetSeq = targetSeq
			syncState = cloneHostState(e.state)
		}
		p.mu.Unlock()
		p.emitPhaseAndSubscribers(syncState)

		gapRetries := 0
		lastSyncEmitAt := time.Time{}
		for {
			pageCtx, pageCancel := context.WithTimeout(ctx, connectReplayPageTimeout)
			var page protocol.ReplayEventsResult
			pageErr := rpcConn.Call(pageCtx, protocol.MethodEventsReplay, protocol.ReplayEventsParams{
				AfterSeq: localLastSeq,
				Limit:    replayPageLimit,
			}, &page)
			pageCancel()
			if pageErr != nil {
				_ = rpcConn.CloseNow()
				p.failHostConnection(hostID, rpcConn, normalizeSecurityOrTransportError(host, pageErr), fromAutoReconnect)
				return pageErr
			}

			var delivered []protocol.EventEnvelope
			var gapDetected bool
			var batchState HostState
			deliverMu.Lock()
			p.mu.Lock()
			e, ok := p.hosts[hostID]
			if !ok || e.conn != rpcConn {
				p.mu.Unlock()
				deliverMu.Unlock()
				_ = rpcConn.CloseNow()
				return errors.New("client: connection superseded during replay")
			}
			if page.CurrentSeq > targetSeq {
				targetSeq = page.CurrentSeq
			}
			if targetSeq > e.state.SyncTargetSeq {
				e.state.SyncTargetSeq = targetSeq
			}
			if page.Compacted {
				delivered = p.applyAuthoritativeReplayLocked(hostID, e, page.Events)
				if !page.HasMore && page.CurrentSeq > e.localLastSeq {
					e.localLastSeq = page.CurrentSeq
					e.state.SyncLocalSeq = page.CurrentSeq
				}
			} else {
				delivered, _, gapDetected = p.applyContiguousLocked(hostID, e, page.Events)
			}
			localLastSeq = e.localLastSeq
			if localLastSeq > targetSeq {
				targetSeq = localLastSeq
			}
			if e.state.SyncTargetSeq > targetSeq {
				targetSeq = e.state.SyncTargetSeq
			}
			e.state.SyncTargetSeq = targetSeq
			batchState = cloneHostState(e.state)
			p.mu.Unlock()

			for _, ev := range delivered {
				if p.opts.OnEvent != nil {
					p.opts.OnEvent(hostID, ev)
				}
			}
			deliverMu.Unlock()
			now := time.Now()
			if !page.HasMore || lastSyncEmitAt.IsZero() || now.Sub(lastSyncEmitAt) >= syncProgressEmitInterval {
				lastSyncEmitAt = now
				p.emitPhaseAndSubscribers(batchState)
			}

			if gapDetected {
				if len(delivered) > 0 {
					gapRetries = 0
					continue
				}
				gapRetries++
				if gapRetries > maxSeqGapRetries {
					gapErr := fmt.Errorf("client: persistent event sequence gap on host %s at seq %d", hostID, localLastSeq+1)
					_ = rpcConn.CloseNow()
					p.failHostConnection(hostID, rpcConn, normalizeSecurityOrTransportError(host, gapErr), fromAutoReconnect)
					return gapErr
				}
				if err := sleepWithContext(ctx, time.Duration(gapRetries)*50*time.Millisecond); err != nil {
					_ = rpcConn.CloseNow()
					p.failHostConnection(hostID, rpcConn, normalizeSecurityOrTransportError(host, err), fromAutoReconnect)
					return err
				}
				continue
			}

			gapRetries = 0
			if !page.HasMore || len(page.Events) == 0 {
				// On an initial connect with no prior cursor, an empty non-paginated replay
				// with CurrentSeq > 0 establishes CurrentSeq as the live baseline (e.g. a
				// seeded server snapshot whose prior events are not in the replay window).
				// Reconnects (localLastSeq > 0) or non-empty pages never skip missing seqs.
				if localLastSeq == 0 && !gapDetected && len(page.Events) == 0 && !page.HasMore && page.CurrentSeq > 0 {
					p.mu.Lock()
					if cur, ok := p.hosts[hostID]; ok && cur.conn == rpcConn && cur.localLastSeq == 0 {
						localLastSeq = page.CurrentSeq
						cur.localLastSeq = localLastSeq
						cur.state.SyncLocalSeq = localLastSeq
						if localLastSeq > targetSeq {
							targetSeq = localLastSeq
						}
						cur.state.SyncTargetSeq = targetSeq
					}
					p.mu.Unlock()
				}
				break
			}
		}
	}

	// Step 4: Subscribe to live events from localLastSeq onwards.
	subCtx, subCancel := context.WithTimeout(ctx, connectStepRPCTimeout)
	subErr := rpcConn.Call(subCtx, protocol.MethodEventsSubscribe, protocol.SubscribeEventsParams{
		AfterSeq: localLastSeq,
	}, nil)
	subCancel()
	if subErr != nil {
		_ = rpcConn.CloseNow()
		p.failHostConnection(hostID, rpcConn, normalizeSecurityOrTransportError(host, subErr), fromAutoReconnect)
		return subErr
	}
	syncCtx, syncCancel := context.WithTimeout(ctx, connectStepRPCTimeout)
	syncErr := rpcConn.SyncNotifications(syncCtx)
	syncCancel()
	if syncErr != nil {
		_ = rpcConn.CloseNow()
		p.failHostConnection(hostID, rpcConn, normalizeSecurityOrTransportError(host, syncErr), fromAutoReconnect)
		return syncErr
	}

	// Step 5: Drain any pushed events buffered during catch-up, backfill any sequence gaps,
	// reconcile unconfirmed pre-disconnect optimistic bubbles, and enter PhaseLive.
	catchupGapRetries := 0
	lastCatchupSyncEmitAt := time.Time{}
	for {
		var (
			prefix      []protocol.EventEnvelope
			gapDetected bool
			stepState   HostState
			afterSeq    uint64
			enteredLive bool
			liveState   HostState
		)

		deliverMu.Lock()
		p.mu.Lock()
		e, ok := p.hosts[hostID]
		if !ok || e.conn != rpcConn {
			p.mu.Unlock()
			deliverMu.Unlock()
			_ = rpcConn.Close()
			return errors.New("client: connection superseded before PhaseLive")
		}

		prefix, e.catchupQueue, gapDetected = p.applyContiguousLocked(hostID, e, e.catchupQueue)
		noteCatchupQueueLocked(e, e.catchupQueue)
		if e.catchupOverflow {
			// Side-queue overflow must not look like a caught-up cursor. Replay again
			// from localLastSeq; that cursor was not advanced past undelivered events.
			gapDetected = true
			e.catchupOverflow = false
		}
		localLastSeq = e.localLastSeq
		if localLastSeq > targetSeq {
			targetSeq = localLastSeq
		}
		if e.state.SyncTargetSeq > targetSeq {
			targetSeq = e.state.SyncTargetSeq
		}
		e.state.SyncTargetSeq = targetSeq

		if !gapDetected {
			e.catchingUp = false
			e.backfilling = false
			e.localLastSeq = localLastSeq
			e.liveEpoch++
			newEpoch := e.liveEpoch

			// Any optimistic message submitted prior to this PhaseLive transition that was NOT
			// reconciled during handshake + replay catch-up is marked DeliveryFailed = true.
			p.proj.markUnconfirmedOptimisticFailed(hostID, newEpoch)

			e.state.Phase = PhaseLive
			e.state.Host.Connected = true
			e.activeConnectStartedAt = time.Time{}
			e.state.ActiveMode = activeMode
			e.lastLiveMode = activeMode
			if activeMode == protocol.TransportWSS && strings.TrimSpace(dialedAddr) != "" {
				e.lastGoodWSSAddr = strings.TrimSpace(dialedAddr)
			}
			e.state.SyncLocalSeq = localLastSeq
			e.state.SyncTargetSeq = localLastSeq
			p.finishReconnectSuccessLocked(e)
			e.state.LastError = nil
			p.cancelReorderTimerLocked(e)
			p.cancelResumeLagTimerLocked(e)
			liveState = cloneHostState(e.state)
			enteredLive = true
			p.mu.Unlock()
		} else {
			e.state.Phase = PhaseSyncingSeq
			afterSeq = localLastSeq
			stepState = cloneHostState(e.state)
			p.mu.Unlock()
		}

		for _, ev := range prefix {
			if p.opts.OnEvent != nil {
				p.opts.OnEvent(hostID, ev)
			}
		}
		deliverMu.Unlock()

		if enteredLive {
			p.emitPhaseAndSubscribers(liveState)
			return nil
		}

		now := time.Now()
		if lastCatchupSyncEmitAt.IsZero() || now.Sub(lastCatchupSyncEmitAt) >= syncProgressEmitInterval {
			lastCatchupSyncEmitAt = now
			p.emitPhaseAndSubscribers(stepState)
		}

		catchupPageCtx, catchupPageCancel := context.WithTimeout(ctx, connectReplayPageTimeout)
		var page protocol.ReplayEventsResult
		catchupPageErr := rpcConn.Call(catchupPageCtx, protocol.MethodEventsReplay, protocol.ReplayEventsParams{
			AfterSeq: afterSeq,
			Limit:    backfillReplayLimit,
		}, &page)
		catchupPageCancel()
		if catchupPageErr != nil {
			_ = rpcConn.CloseNow()
			p.failHostConnection(hostID, rpcConn, normalizeSecurityOrTransportError(host, catchupPageErr), fromAutoReconnect)
			return catchupPageErr
		}

		var (
			pageDelivered  []protocol.EventEnvelope
			queueDelivered []protocol.EventEnvelope
			pageGap        bool
			queueGap       bool
			pageState      HostState
			pageAdvanced   bool
			caughtUp       bool
		)
		deliverMu.Lock()
		p.mu.Lock()
		e, ok = p.hosts[hostID]
		if !ok || e.conn != rpcConn {
			p.mu.Unlock()
			deliverMu.Unlock()
			_ = rpcConn.CloseNow()
			return errors.New("client: connection superseded during catch-up backfill")
		}
		if page.CurrentSeq > targetSeq {
			targetSeq = page.CurrentSeq
		}
		if targetSeq > e.state.SyncTargetSeq {
			e.state.SyncTargetSeq = targetSeq
		}
		prevLocalSeq := e.localLastSeq
		if page.Compacted {
			pageDelivered = p.applyAuthoritativeReplayLocked(hostID, e, page.Events)
			if !page.HasMore && page.CurrentSeq > e.localLastSeq {
				e.localLastSeq = page.CurrentSeq
				e.state.SyncLocalSeq = page.CurrentSeq
			}
		} else {
			pageDelivered, _, pageGap = p.applyContiguousLocked(hostID, e, page.Events)
		}
		pageAdvanced = len(pageDelivered) > 0 || e.localLastSeq > prevLocalSeq
		queueDelivered, e.catchupQueue, queueGap = p.applyContiguousLocked(hostID, e, e.catchupQueue)
		noteCatchupQueueLocked(e, e.catchupQueue)
		replayOverflow := e.catchupOverflow
		if replayOverflow {
			e.catchupOverflow = false
		}
		localLastSeq = e.localLastSeq
		if localLastSeq > targetSeq {
			targetSeq = localLastSeq
		}
		if e.state.SyncTargetSeq > targetSeq {
			targetSeq = e.state.SyncTargetSeq
		}
		e.state.SyncTargetSeq = targetSeq

		canHandoffTailToReorder := !page.HasMore && !pageGap && queueGap &&
			len(e.catchupQueue) > 0 &&
			len(e.catchupQueue) <= maxLiveReorderQueueLen &&
			(page.CurrentSeq > 0 || e.localLastSeq == 0) &&
			e.catchupQueue[0].Seq > page.CurrentSeq &&
			e.catchupQueue[0].Seq-e.localLastSeq <= maxLiveReorderGap &&
			p.liveReorderGrace() > 0
		caughtUp = (!page.HasMore && !pageGap && !queueGap && len(e.catchupQueue) == 0 && !replayOverflow) || (canHandoffTailToReorder && !replayOverflow)
		if caughtUp {
			e.catchingUp = false
			e.backfilling = false
			e.localLastSeq = localLastSeq
			e.liveEpoch++
			newEpoch := e.liveEpoch

			p.proj.markUnconfirmedOptimisticFailed(hostID, newEpoch)

			e.state.Phase = PhaseLive
			e.state.Host.Connected = true
			e.activeConnectStartedAt = time.Time{}
			e.state.ActiveMode = activeMode
			e.lastLiveMode = activeMode
			if activeMode == protocol.TransportWSS && strings.TrimSpace(dialedAddr) != "" {
				e.lastGoodWSSAddr = strings.TrimSpace(dialedAddr)
			}
			e.state.SyncLocalSeq = localLastSeq
			e.state.SyncTargetSeq = localLastSeq
			p.finishReconnectSuccessLocked(e)
			e.state.LastError = nil
			if canHandoffTailToReorder {
				p.armReorderTimerLocked(hostID, e, rpcConn)
			} else {
				p.cancelReorderTimerLocked(e)
			}
			p.cancelResumeLagTimerLocked(e)
			liveState = cloneHostState(e.state)
			p.mu.Unlock()
		} else {
			pageState = cloneHostState(e.state)
			p.mu.Unlock()
		}

		for _, ev := range pageDelivered {
			if p.opts.OnEvent != nil {
				p.opts.OnEvent(hostID, ev)
			}
		}
		for _, ev := range queueDelivered {
			if p.opts.OnEvent != nil {
				p.opts.OnEvent(hostID, ev)
			}
		}
		deliverMu.Unlock()

		if caughtUp {
			p.emitPhaseAndSubscribers(liveState)
			return nil
		}

		now = time.Now()
		if lastCatchupSyncEmitAt.IsZero() || now.Sub(lastCatchupSyncEmitAt) >= syncProgressEmitInterval {
			lastCatchupSyncEmitAt = now
			p.emitPhaseAndSubscribers(pageState)
		}

		if len(prefix) > 0 || len(pageDelivered) > 0 || len(queueDelivered) > 0 || pageAdvanced || replayOverflow {
			catchupGapRetries = 0
			continue
		}
		catchupGapRetries++
		if catchupGapRetries > maxSeqGapRetries {
			gapErr := fmt.Errorf("client: persistent event sequence gap on host %s at seq %d", hostID, localLastSeq+1)
			_ = rpcConn.CloseNow()
			p.failHostConnection(hostID, rpcConn, normalizeSecurityOrTransportError(host, gapErr), fromAutoReconnect)
			return gapErr
		}
		if err := sleepWithContext(ctx, time.Duration(catchupGapRetries)*50*time.Millisecond); err != nil {
			_ = rpcConn.CloseNow()
			p.failHostConnection(hostID, rpcConn, normalizeSecurityOrTransportError(host, err), fromAutoReconnect)
			return err
		}
	}
}

func mergeAddressCandidates(primary string, lists ...[]string) []string {
	primaryTrim := strings.TrimSpace(primary)
	seen := make(map[string]struct{}, 4)
	out := make([]string, 0, 4)
	add := func(raw string) {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			return
		}
		if _, dup := seen[trimmed]; dup {
			return
		}
		seen[trimmed] = struct{}{}
		out = append(out, trimmed)
	}
	add(primaryTrim)
	for _, list := range lists {
		for _, item := range list {
			add(item)
		}
	}
	if len(out) == 0 || (len(out) == 1 && out[0] == primaryTrim) {
		return nil
	}
	return out
}

func orderedWSSCandidates(host protocol.HostInfo, lastGood string) []string {
	primary := strings.TrimSpace(host.Address)
	lastGood = strings.TrimSpace(lastGood)
	seen := make(map[string]struct{}, len(host.AddressCandidates)+1)
	raw := make([]string, 0, len(host.AddressCandidates)+1)
	add := func(addr string) {
		a := strings.TrimSpace(addr)
		if a == "" {
			return
		}
		if _, dup := seen[a]; dup {
			return
		}
		seen[a] = struct{}{}
		raw = append(raw, a)
	}
	add(primary)
	for _, cand := range host.AddressCandidates {
		add(cand)
	}
	if len(raw) == 0 {
		return []string{primary}
	}
	if lastGood != "" {
		if _, ok := seen[lastGood]; ok && raw[0] != lastGood {
			ordered := make([]string, 0, len(raw))
			ordered = append(ordered, lastGood)
			for _, a := range raw {
				if a != lastGood {
					ordered = append(ordered, a)
				}
			}
			return ordered
		}
	}
	return raw
}

func (p *Pool) transitionToFallbackRelay(hostID string) {
	var fallbackState HostState
	var hasHost bool
	p.mu.Lock()
	if e, ok := p.hosts[hostID]; ok {
		e.state.ActiveMode = protocol.TransportRelay
		e.state.Phase = PhaseFallbackRelay
		e.state.Host.Connected = false
		e.state.LastError = nil
		fallbackState = cloneHostState(e.state)
		hasHost = true
	}
	p.mu.Unlock()
	if hasHost {
		p.emitPhaseAndSubscribers(fallbackState)
	}
}

func (p *Pool) dialWSSCandidates(
	ctx context.Context,
	baseCfg transport.EndpointConfig,
	addrs []string,
) (transport.Stream, string, error) {
	if len(addrs) <= 1 {
		cfg := baseCfg
		if len(addrs) == 1 {
			cfg.Address = addrs[0]
		}
		stream, err := p.wssDialer.Dial(ctx, cfg)
		return stream, cfg.Address, err
	}

	raceCtx, cancelRace := context.WithCancel(ctx)
	type wssAttempt struct {
		stream transport.Stream
		addr   string
		err    error
	}
	resCh := make(chan wssAttempt, len(addrs))
	var wg sync.WaitGroup
	launch := func(addr string) {
		wg.Add(1)
		go func(target string) {
			defer wg.Done()
			defer recoverBackgroundPanic("dialWSSCandidates")
			c := baseCfg
			c.Address = target
			s, err := p.wssDialer.Dial(raceCtx, c)
			resCh <- wssAttempt{stream: s, addr: target, err: err}
		}(addr)
	}

	drainLosers := func() {
		cancelRace()
		go func() {
			defer recoverBackgroundPanic("dialWSSCandidates.drainLosers")
			wg.Wait()
			close(resCh)
			for extra := range resCh {
				if extra.stream != nil {
					_ = extra.stream.Close()
				}
			}
		}()
	}

	launch(addrs[0])
	nextIdx := 1
	launched := 1
	completed := 0
	var firstErr error

	staggerTimer := time.NewTimer(defaultWSSCandidateStagger)
	defer staggerTimer.Stop()

	stopAndDrainTimer := func(t *time.Timer) {
		if !t.Stop() {
			select {
			case <-t.C:
			default:
			}
		}
	}

	for completed < len(addrs) {
		if nextIdx < len(addrs) {
			select {
			case res := <-resCh:
				completed++
				if res.err == nil {
					drainLosers()
					return res.stream, res.addr, nil
				}
				if isNonFallbackSecurityError(res.err) {
					drainLosers()
					return nil, res.addr, res.err
				}
				if firstErr == nil {
					firstErr = res.err
				}
				// Fast-advance immediately if all currently in-flight candidates already failed.
				if completed == launched && nextIdx < len(addrs) {
					stopAndDrainTimer(staggerTimer)
					launch(addrs[nextIdx])
					nextIdx++
					launched++
					if nextIdx < len(addrs) {
						staggerTimer.Reset(defaultWSSCandidateStagger)
					}
				}
			case <-staggerTimer.C:
				launch(addrs[nextIdx])
				nextIdx++
				launched++
				if nextIdx < len(addrs) {
					staggerTimer.Reset(defaultWSSCandidateStagger)
				}
			case <-ctx.Done():
				drainLosers()
				return nil, "", ctx.Err()
			}
		} else {
			select {
			case res := <-resCh:
				completed++
				if res.err == nil {
					drainLosers()
					return res.stream, res.addr, nil
				}
				if isNonFallbackSecurityError(res.err) {
					drainLosers()
					return nil, res.addr, res.err
				}
				if firstErr == nil {
					firstErr = res.err
				}
			case <-ctx.Done():
				drainLosers()
				return nil, "", ctx.Err()
			}
		}
	}

	cancelRace()
	wg.Wait()
	return nil, "", firstErr
}

func (p *Pool) dialWithSecurityGate(
	ctx context.Context,
	host protocol.HostInfo,
	token string,
	lastGoodWSSAddr string,
	lastLiveMode protocol.TransportMode,
) (transport.Stream, protocol.TransportMode, string, error) {
	var relayEndpoint *protocol.RelayEndpoint
	if strings.TrimSpace(host.RelayURL) != "" && strings.TrimSpace(host.RelayRouteID) != "" {
		relayEndpoint = &protocol.RelayEndpoint{
			RelayURL:            strings.TrimSpace(host.RelayURL),
			RouteID:             strings.TrimSpace(host.RelayRouteID),
			HostPublicKeyX25519: strings.TrimSpace(host.HostPublicKeyX25519),
		}
	}

	cfg := transport.EndpointConfig{
		HostID:                host.ID,
		PrimaryMode:           host.Mode,
		Address:               host.Address,
		Token:                 token,
		CertFingerprintSHA256: host.CertFingerprintSHA256,
		RelayFallback:         relayEndpoint,
	}

	switch host.Mode {
	case protocol.TransportLocal:
		stream, err := p.localDialer.Dial(ctx, cfg)
		return stream, protocol.TransportLocal, host.Address, err

	case protocol.TransportSSH:
		stream, err := p.sshDialer.Dial(ctx, cfg)
		return stream, protocol.TransportSSH, host.Address, err

	case protocol.TransportRelay:
		stream, err := p.relayDialer.Dial(ctx, cfg)
		return stream, protocol.TransportRelay, host.RelayURL, err

	case protocol.TransportWSS:
		wssAddrs := orderedWSSCandidates(host, lastGoodWSSAddr)
		if relayEndpoint == nil {
			stream, dialedAddr, err := p.dialWSSCandidates(ctx, cfg, wssAddrs)
			return stream, protocol.TransportWSS, dialedAddr, err
		}

		wssTimeout := p.opts.WSSDialTimeout
		if wssTimeout <= 0 {
			wssTimeout = defaultWSSDialTimeout
		}
		headStart := defaultRelayHeadStart
		if lastLiveMode == protocol.TransportRelay {
			headStart = defaultRelayWarmHeadStart
		}
		if headStart > wssTimeout {
			headStart = wssTimeout
		}

		// When headStart covers the full WSS timeout (e.g. tight explicit WSSDialTimeout),
		// run direct WSS first and fall back to Relay cleanly on non-security failures.
		if headStart >= wssTimeout {
			wssCtx, cancelWSS := context.WithTimeout(ctx, wssTimeout)
			stream, dialedAddr, err := p.dialWSSCandidates(wssCtx, cfg, wssAddrs)
			cancelWSS()
			if err == nil {
				return stream, protocol.TransportWSS, dialedAddr, nil
			}
			// CRITICAL SECURITY GATE (P1-5):
			// Certificate fingerprint mismatch MUST NEVER fall back to E2EE Relay.
			if isNonFallbackSecurityError(err) || ctx.Err() != nil {
				return nil, protocol.TransportWSS, dialedAddr, err
			}
			p.transitionToFallbackRelay(host.ID)
			relayCfg := cfg
			relayCfg.PrimaryMode = protocol.TransportRelay
			relayStream, relayErr := p.relayDialer.Dial(ctx, relayCfg)
			return relayStream, protocol.TransportRelay, host.RelayURL, relayErr
		}

		// Staggered Happy Eyeballs WSS -> Relay racing:
		// Direct WSS gets an exclusive head start (1.2s normal, 400ms when last active mode was Relay).
		// Reachable VPN/LAN WSS wins during headStart with Relay untouched; reachable MITM fails
		// TLS leaf pinning during headStart with Relay untouched; blackholed off-VPN IPs trigger
		// concurrent Relay racing after headStart while keeping WSS alive until wssTimeout.
		wssCtx, cancelWSS := context.WithTimeout(ctx, wssTimeout)
		defer cancelWSS()
		type wssRes struct {
			stream transport.Stream
			addr   string
			err    error
		}
		wssCh := make(chan wssRes, 1)
		go func() {
			defer recoverBackgroundPanic("dialWithFallback.wss")
			s, addr, err := p.dialWSSCandidates(wssCtx, cfg, wssAddrs)
			wssCh <- wssRes{stream: s, addr: addr, err: err}
		}()

		headTimer := time.NewTimer(headStart)
		var (
			wssDone bool
			wssErr  error
		)
		select {
		case res := <-wssCh:
			headTimer.Stop()
			cancelWSS()
			if res.err == nil {
				return res.stream, protocol.TransportWSS, res.addr, nil
			}
			// CRITICAL SECURITY GATE (P1-5):
			// Certificate fingerprint mismatch MUST NEVER fall back to E2EE Relay.
			if isNonFallbackSecurityError(res.err) || ctx.Err() != nil {
				return nil, protocol.TransportWSS, res.addr, res.err
			}
			wssDone = true
			wssErr = res.err
		case <-headTimer.C:
			// Head start elapsed while WSS is still dialing; race Relay concurrently.
		case <-ctx.Done():
			headTimer.Stop()
			cancelWSS()
			go func() {
				defer recoverBackgroundPanic("dialWithFallback.drainWSSCancel")
				if res := <-wssCh; res.stream != nil {
					_ = res.stream.Close()
				}
			}()
			return nil, protocol.TransportWSS, "", ctx.Err()
		}

		p.transitionToFallbackRelay(host.ID)
		relayCfg := cfg
		relayCfg.PrimaryMode = protocol.TransportRelay

		if wssDone {
			relayStream, relayErr := p.relayDialer.Dial(ctx, relayCfg)
			return relayStream, protocol.TransportRelay, host.RelayURL, relayErr
		}

		relayCtx, cancelRelay := context.WithCancel(ctx)
		defer cancelRelay()
		type relayRes struct {
			stream transport.Stream
			err    error
		}
		relayCh := make(chan relayRes, 1)
		go func() {
			defer recoverBackgroundPanic("dialWithFallback.relay")
			s, err := p.relayDialer.Dial(relayCtx, relayCfg)
			relayCh <- relayRes{stream: s, err: err}
		}()

		drainWSS := func() {
			cancelWSS()
			go func() {
				defer recoverBackgroundPanic("dialWithFallback.drainWSS")
				if r := <-wssCh; r.stream != nil {
					_ = r.stream.Close()
				}
			}()
		}
		drainRelay := func() {
			cancelRelay()
			go func() {
				defer recoverBackgroundPanic("dialWithFallback.drainRelay")
				if r := <-relayCh; r.stream != nil {
					_ = r.stream.Close()
				}
			}()
		}

		var relayDone bool
		var relayErr error
		for !wssDone || !relayDone {
			select {
			case res := <-wssCh:
				wssDone = true
				if res.err == nil {
					drainRelay()
					cancelWSS()
					return res.stream, protocol.TransportWSS, res.addr, nil
				}
				if isNonFallbackSecurityError(res.err) {
					drainRelay()
					cancelWSS()
					return nil, protocol.TransportWSS, res.addr, res.err
				}
				wssErr = res.err
				wssCh = nil
			case res := <-relayCh:
				relayDone = true
				if res.err == nil {
					if !wssDone {
						drainWSS()
					} else {
						cancelWSS()
					}
					cancelRelay()
					return res.stream, protocol.TransportRelay, host.RelayURL, nil
				}
				relayErr = res.err
				relayCh = nil
			case <-ctx.Done():
				if !wssDone {
					drainWSS()
				} else {
					cancelWSS()
				}
				if !relayDone {
					drainRelay()
				} else {
					cancelRelay()
				}
				return nil, protocol.TransportRelay, "", ctx.Err()
			}
		}
		cancelWSS()
		cancelRelay()
		if relayErr != nil {
			return nil, protocol.TransportRelay, host.RelayURL, relayErr
		}
		return nil, protocol.TransportWSS, "", wssErr

	default:
		return nil, host.Mode, "", protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			fmt.Sprintf("unsupported transport mode %q", host.Mode),
			map[string]any{"mode": string(host.Mode)},
		)
	}
}

func isNonFallbackSecurityError(err error) bool {
	return transport.IsNonFallbackSecurityError(err)
}

func normalizeSecurityOrTransportError(host protocol.HostInfo, err error) *protocol.RPCError {
	if err == nil {
		return nil
	}
	var rpcErr *protocol.RPCError
	if errors.As(err, &rpcErr) && rpcErr != nil {
		cp := cloneRPCError(rpcErr)
		if cp.ErrorCode == protocol.ErrCertFingerprintMismatch || cp.ErrorCode == protocol.ErrRelayE2EEAuthFailed {
			if cp.Args == nil {
				cp.Args = make(map[string]any, 3)
			}
			hostLabel := host.Name
			if hostLabel == "" {
				hostLabel = host.Address
			}
			if hostLabel == "" {
				hostLabel = host.ID
			}
			if v, ok := cp.Args["host"]; !ok || fmt.Sprint(v) == "" {
				cp.Args["host"] = hostLabel
			}
			if _, ok := cp.Args["expected"]; !ok {
				cp.Args["expected"] = ""
			}
			if _, ok := cp.Args["actual"]; !ok {
				cp.Args["actual"] = ""
			}
		}
		return cp
	}
	return protocol.NewRPCError(protocol.CodeInternalError, protocol.ErrInternal, err.Error(), nil)
}

func connectingPhaseForMode(mode protocol.TransportMode) ConnectionPhase {
	switch mode {
	case protocol.TransportLocal:
		return PhaseConnectingLocal
	case protocol.TransportSSH:
		return PhaseConnectingSSH
	case protocol.TransportWSS:
		return PhaseConnectingWSS
	case protocol.TransportRelay:
		return PhaseFallbackRelay
	default:
		return PhaseDisconnected
	}
}

func (p *Pool) failHostConnection(hostID string, expectedConn *RPCConn, rpcErr *protocol.RPCError, fromAutoReconnect bool) {
	var st HostState
	var updated bool

	p.mu.Lock()
	if e, ok := p.hosts[hostID]; ok {
		if (expectedConn == nil && e.conn == nil) || (expectedConn != nil && e.conn == expectedConn) {
			e.conn = nil
			e.probeInFlight = false
			e.probeConn = nil
			e.activeConnectStartedAt = time.Time{}
			e.immediateNextReconnect = false
			e.catchingUp = false
			e.backfilling = false
			e.lastEventAt = time.Time{}
			clearCatchupQueueLocked(e)
			p.cancelReorderTimerLocked(e)
			p.cancelResumeLagTimerLocked(e)
			e.state.Phase = PhaseDisconnected
			e.state.Host.Connected = false
			e.state.LastError = cloneRPCError(rpcErr)
			// A failure inside runAutoReconnect must not cancel that loop. A manual
			// ConnectHost failure (Kotlin's bounded retries) still arms the unlimited
			// Go loop so recovery continues after the caller gives up.
			if !fromAutoReconnect && !e.manualDisconnect && !p.closed.Load() && !p.opts.DisableAutoReconnect && !isNonFallbackSecurityError(rpcErr) && e.reconnCancel == nil {
				p.scheduleReconnectLocked(e, hostID, false)
			}
			st = cloneHostState(e.state)
			updated = true
		}
	}
	p.mu.Unlock()

	if updated {
		p.emitPhaseAndSubscribers(st)
	}
}

func (p *Pool) handleUnexpectedDisconnect(hostID string, conn *RPCConn, err error) {
	var rpcErr *protocol.RPCError
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrClosedPipe) {
		p.mu.RLock()
		var host protocol.HostInfo
		if e, ok := p.hosts[hostID]; ok {
			host = e.state.Host
		}
		p.mu.RUnlock()
		rpcErr = normalizeSecurityOrTransportError(host, err)
	}

	var st HostState
	var updated bool
	var orphanPTYs []*PTYConn

	p.mu.Lock()
	if e, ok := p.hosts[hostID]; ok && e.conn == conn {
		immediate := e.immediateNextReconnect
		e.immediateNextReconnect = false
		e.conn = nil
		e.probeInFlight = false
		e.probeConn = nil
		e.activeConnectStartedAt = time.Time{}
		e.catchingUp = false
		e.backfilling = false
		e.lastEventAt = time.Time{}
		clearCatchupQueueLocked(e)
		p.cancelReorderTimerLocked(e)
		p.cancelResumeLagTimerLocked(e)
		e.state.Phase = PhaseDisconnected
		e.state.Host.Connected = false
		e.state.LastError = rpcErr
		for _, pty := range e.ptys {
			orphanPTYs = append(orphanPTYs, pty)
		}
		clear(e.ptys)
		if !isNonFallbackSecurityError(rpcErr) {
			p.scheduleReconnectLocked(e, hostID, immediate)
		}
		st = cloneHostState(e.state)
		updated = true
	}
	p.mu.Unlock()

	for _, pty := range orphanPTYs {
		pty.markEOF()
		go func(orphan *PTYConn) {
			defer recoverBackgroundPanic("disconnect.closeOrphanPTY")
			_ = orphan.Close()
		}(pty)
	}
	if updated {
		p.emitPhaseAndSubscribers(st)
	}
}

func (p *Pool) cancelReconnectLocked(e *hostEntry) {
	if e == nil {
		return
	}
	e.reconnSeq++
	e.state.AutoReconnectActive = false
	if e.reconnCancel != nil {
		e.reconnCancel()
		e.reconnCancel = nil
	}
}

func (p *Pool) scheduleReconnectLocked(e *hostEntry, hostID string, immediateFirst bool) {
	if p.closed.Load() || p.opts.DisableAutoReconnect || e == nil || e.manualDisconnect {
		return
	}
	p.cancelReconnectLocked(e)
	reconnCtx, cancelReconn := context.WithCancel(p.bgCtx)
	e.reconnCancel = cancelReconn
	e.state.AutoReconnectActive = true
	if e.reconnWakeCh == nil {
		e.reconnWakeCh = make(chan struct{}, 1)
	} else {
		select {
		case <-e.reconnWakeCh:
		default:
		}
	}
	wake := e.reconnWakeCh
	seq := e.reconnSeq
	base := p.effectiveReconnectSchedule()
	var schedule []time.Duration
	if immediateFirst {
		schedule = make([]time.Duration, 0, len(base)+1)
		schedule = append(schedule, 0)
		schedule = append(schedule, base...)
	} else {
		schedule = base
	}
	p.reconnWG.Add(1)
	go p.runAutoReconnect(reconnCtx, hostID, seq, schedule, wake)
}

// ResumeConnections wakes a sleeping auto-reconnect wait for one immediate attempt.
// It does not cancel in-flight dials younger than defaultWSSDialTimeout, does not
// clear reconnFailures, and does not tear down an already running reconnect loop.
// ResumeConnectionsForRouteChange is the explicit route-generation path: it cancels
// only dials whose start time is strictly before routeChangedAt.
func (p *Pool) ResumeConnections(ctx context.Context) {
	p.resumeConnections(ctx, time.Time{})
}

// ResumeConnectionsForRouteChange resumes hosts after a network-route generation change.
// routeChangedAt is the instant the new route became current. Zero means now.
func (p *Pool) ResumeConnectionsForRouteChange(ctx context.Context, routeChangedAt time.Time) {
	if routeChangedAt.IsZero() {
		routeChangedAt = time.Now()
	}
	p.resumeConnections(ctx, routeChangedAt)
}

func (p *Pool) resumeConnections(ctx context.Context, routeChangedAt time.Time) {
	if p.closed.Load() {
		return
	}
	if ctx != nil && ctx.Err() != nil {
		return
	}

	type liveProbeTarget struct {
		hostID string
		conn   *RPCConn
	}
	var liveTargets []liveProbeTarget
	var staleDialCancels []context.CancelFunc
	var staleConnectConns []*RPCConn

	p.mu.Lock()
	if p.closed.Load() {
		p.mu.Unlock()
		return
	}
	now := time.Now()
	for _, hostID := range p.hostOrder {
		e, ok := p.hosts[hostID]
		if !ok || e.manualDisconnect {
			continue
		}
		switch e.state.Phase {
		case PhaseDisconnected:
			if e.conn == nil && !(e.state.LastError != nil && isNonFallbackSecurityError(e.state.LastError)) && !p.opts.DisableAutoReconnect {
				if e.reconnCancel != nil {
					p.wakeReconnectLocked(e)
				} else {
					p.scheduleReconnectLocked(e, hostID, true)
				}
			}
		case PhaseConnectingLocal, PhaseConnectingWSS, PhaseConnectingSSH, PhaseFallbackRelay:
			// Ordinary resume never kills a handshake that has been dialing for less
			// than defaultWSSDialTimeout. Route changes cancel only dials that started
			// before the new route existed.
			cancelDial := false
			if !p.opts.DisableAutoReconnect && e.conn == nil && e.activeDialCancel != nil && !e.activeDialStartedAt.IsZero() {
				if !routeChangedAt.IsZero() {
					cancelDial = e.activeDialStartedAt.Before(routeChangedAt)
				} else {
					cancelDial = now.Sub(e.activeDialStartedAt) >= defaultWSSDialTimeout
				}
			}
			connectStale := !p.opts.DisableAutoReconnect && e.conn != nil && !e.activeConnectStartedAt.IsZero() &&
				(now.Sub(e.activeConnectStartedAt) >= staleConnectCancelGrace ||
					(!routeChangedAt.IsZero() && e.activeConnectStartedAt.Before(routeChangedAt)))
			if cancelDial {
				if e.activeDialAborted != nil {
					e.activeDialAborted.Store(true)
				}
				staleDialCancels = append(staleDialCancels, e.activeDialCancel)
				e.activeDialCancel = nil
				e.activeDialAborted = nil
				e.activeDialStartedAt = time.Time{}
				p.scheduleReconnectLocked(e, hostID, true)
			} else if connectStale {
				staleConnectConns = append(staleConnectConns, e.conn)
				e.conn = nil
				e.probeInFlight = false
				e.probeConn = nil
				e.activeConnectStartedAt = time.Time{}
				e.catchingUp = false
				e.backfilling = false
				clearCatchupQueueLocked(e)
				p.cancelReorderTimerLocked(e)
				p.cancelResumeLagTimerLocked(e)
				p.scheduleReconnectLocked(e, hostID, true)
			}
		case PhaseSyncingSeq, PhaseLive:
			if e.conn != nil && (!e.probeInFlight || e.probeConn != e.conn) {
				e.probeInFlight = true
				e.probeConn = e.conn
				liveTargets = append(liveTargets, liveProbeTarget{
					hostID: hostID,
					conn:   e.conn,
				})
				p.probeWG.Add(1)
			}
		}
	}
	p.mu.Unlock()

	for _, cancelDial := range staleDialCancels {
		cancelDial()
	}
	for _, conn := range staleConnectConns {
		_ = conn.CloseNow()
	}

	pingTimeout := p.opts.ResumePingTimeout
	if pingTimeout <= 0 {
		pingTimeout = defaultResumePingTimeout
	}
	if routeChangedAt.IsZero() && pingTimeout == defaultResumePingTimeout {
		pingTimeout = relaxedResumePingTimeout
	}
	for _, target := range liveTargets {
		go func(hostID string, conn *RPCConn) {
			defer p.probeWG.Done()
			clearProbe := func() {
				p.mu.Lock()
				if e, ok := p.hosts[hostID]; ok && e.probeConn == conn {
					e.probeInFlight = false
					e.probeConn = nil
				}
				p.mu.Unlock()
			}
			defer clearProbe()
			defer recoverBackgroundPanic("resumeConnections.probe")

			pingCtx, cancel := context.WithTimeout(p.bgCtx, pingTimeout)
			var pong struct {
				CurrentSeq uint64 `json:"current_seq"`
			}
			err := conn.ProbeCall(pingCtx, protocol.MethodDaemonPing, map[string]any{}, &pong)
			cancel()
			if err == nil {
				clearProbe()
				if p.closed.Load() || p.bgCtx.Err() != nil {
					return
				}
				type incompleteTarget struct {
					id        string
					running   bool
					updatedAt time.Time
				}
				var (
					needBackfill bool
					syncState    HostState
					incomplete   []incompleteTarget
				)
				p.mu.Lock()
				if e, ok := p.hosts[hostID]; ok && e.conn == conn && !p.closed.Load() {
					if !e.catchingUp && !e.backfilling && pong.CurrentSeq > e.localLastSeq {
						if e.lastEventAt.IsZero() || time.Since(e.lastEventAt) >= heartbeatQuietLagWindow || p.resumeLagGrace() <= 0 {
							p.cancelReorderTimerLocked(e)
							p.cancelResumeLagTimerLocked(e)
							if pong.CurrentSeq > e.state.SyncTargetSeq {
								e.state.SyncTargetSeq = pong.CurrentSeq
							}
							syncTargetFromQueueLocked(e)
							e.catchingUp = true
							e.state.Phase = PhaseSyncingSeq
							e.backfilling = true
							needBackfill = true
							p.backfillWG.Add(1)
							syncState = cloneHostState(e.state)
						} else {
							p.armResumeLagTimerLocked(hostID, e, conn, pong.CurrentSeq)
						}
					}
					for sid, sess := range p.proj.sessions {
						if sess.HostID != hostID || sess.Archived || sess.Ephemeral {
							continue
						}
						if p.proj.isSessionTimelineIncompleteLocked(sid) {
							incomplete = append(incomplete, incompleteTarget{
								id:        sid,
								running:   sess.Status == protocol.SessionRunning,
								updatedAt: sess.UpdatedAt,
							})
						}
					}
				}
				p.mu.Unlock()

				if needBackfill {
					p.emitPhaseAndSubscribers(syncState)
					go p.backfillGap(hostID, conn)
				}
				if len(incomplete) > 0 {
					sort.Slice(incomplete, func(i, j int) bool {
						if incomplete[i].running != incomplete[j].running {
							return incomplete[i].running
						}
						if !incomplete[i].updatedAt.Equal(incomplete[j].updatedAt) {
							return incomplete[i].updatedAt.After(incomplete[j].updatedAt)
						}
						return incomplete[i].id < incomplete[j].id
					})
					catchupCtx, cancelCatchup := context.WithTimeout(p.bgCtx, 45*time.Second)
					defer cancelCatchup()
					for _, t := range incomplete {
						if catchupCtx.Err() != nil || p.closed.Load() {
							return
						}
						_ = p.HydrateSessionTimeline(catchupCtx, hostID, t.id)
					}
				}
				return
			}
			var rpcErr *protocol.RPCError
			if errors.As(err, &rpcErr) && rpcErr != nil && rpcErr.Code == protocol.CodeMethodNotFound {
				return
			}
			if p.closed.Load() || p.bgCtx.Err() != nil {
				return
			}

			p.mu.Lock()
			e, ok := p.hosts[hostID]
			stillActive := ok && !e.manualDisconnect && e.conn == conn
			detachStaleConnectSync := stillActive && e.state.Phase == PhaseSyncingSeq && e.catchingUp && !e.backfilling
			if detachStaleConnectSync {
				// Half-open socket froze during connectHost's initial events.replay catch-up:
				// detach immediately and schedule reconnect directly so connectHost's CloseNow
				// error cleanup cannot race with ForceDisconnect's onDisconnect callback.
				e.conn = nil
				e.probeInFlight = false
				e.probeConn = nil
				e.activeConnectStartedAt = time.Time{}
				e.catchingUp = false
				e.backfilling = false
				clearCatchupQueueLocked(e)
				p.cancelReorderTimerLocked(e)
				p.cancelResumeLagTimerLocked(e)
				p.scheduleReconnectLocked(e, hostID, true)
			} else if stillActive {
				e.immediateNextReconnect = true
			}
			p.mu.Unlock()
			if detachStaleConnectSync {
				_ = conn.CloseNow()
			} else if stillActive {
				conn.ForceDisconnect(err)
			}
		}(target.hostID, target.conn)
	}
}

func (p *Pool) effectiveReconnectSchedule() []time.Duration {
	if len(p.opts.ReconnectSchedule) > 0 {
		out := make([]time.Duration, len(p.opts.ReconnectSchedule))
		copy(out, p.opts.ReconnectSchedule)
		return out
	}
	return defaultReconnectSchedule
}

func (p *Pool) runAutoReconnect(ctx context.Context, hostID string, seq uint64, schedule []time.Duration, wake <-chan struct{}) {
	defer p.reconnWG.Done()
	defer p.detachReconnectLoop(hostID, seq)
	defer recoverBackgroundPanic("runAutoReconnect")
	if len(schedule) == 0 {
		schedule = defaultReconnectSchedule
	}
	for attempt := 0; ; attempt++ {
		wait := schedule[min(attempt, len(schedule)-1)]
		if wait > maxAutoReconnectWait {
			wait = maxAutoReconnectWait
		}
		if p.reconnectDormant.Load() {
			wait = p.dormantReconnectWait()
		} else {
			wait = p.jitterReconnectWait(wait)
		}
		if wait > 0 {
			timer := time.NewTimer(wait)
			woke := false
			for !woke {
				select {
				case <-ctx.Done():
					timer.Stop()
					return
				case <-timer.C:
					woke = true
				case <-wake:
					if p.reconnectDormant.Load() {
						continue
					}
					if !timer.Stop() {
						select {
						case <-timer.C:
						default:
						}
					}
					woke = true
				}
			}
		}
		if ctx.Err() != nil || p.closed.Load() {
			return
		}

		p.mu.RLock()
		e, ok := p.hosts[hostID]
		stillValid := ok && !e.manualDisconnect && e.reconnSeq == seq && e.conn == nil
		p.mu.RUnlock()
		if !stillValid {
			return
		}
		if !p.acquireReconnectDial(ctx) {
			return
		}

		dialCtx, dialCancel := context.WithTimeout(ctx, 45*time.Second)
		err := p.connectHost(dialCtx, hostID, true)
		dialCancel()
		p.releaseReconnectDial()
		if err == nil {
			return
		}
		if ctx.Err() != nil || p.closed.Load() || isNonFallbackSecurityError(err) {
			return
		}

		p.mu.Lock()
		e2, ok2 := p.hosts[hostID]
		keepTrying := ok2 && !e2.manualDisconnect && e2.reconnSeq == seq && e2.conn == nil
		var alertState HostState
		emitAlert := false
		if keepTrying {
			e2.reconnFailures++
			e2.state.ReconnectFailures = e2.reconnFailures
			if e2.reconnFailures == MaxReconnectFailuresBeforeAlert {
				alertState = cloneHostState(e2.state)
				emitAlert = true
			}
		}
		p.mu.Unlock()
		if !keepTrying {
			return
		}
		if emitAlert {
			p.emitPhaseAndSubscribers(alertState)
		}
	}
}

// SetReconnectDormant stretches background reconnect waits to 30-60s. Leaving
// dormant wakes current waits; entering dormant does not reset the failure count
// or the in-progress timer, and ResumeConnections will not shorten a dormant wait.
func (p *Pool) SetReconnectDormant(dormant bool) {
	if p == nil {
		return
	}
	prev := p.reconnectDormant.Swap(dormant)
	if dormant || prev == dormant {
		return
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	for _, e := range p.hosts {
		p.wakeReconnectLocked(e)
	}
}

func (p *Pool) wakeReconnectLocked(e *hostEntry) {
	if e == nil || e.reconnWakeCh == nil {
		return
	}
	select {
	case e.reconnWakeCh <- struct{}{}:
	default:
	}
}

func (p *Pool) jitterReconnectWait(wait time.Duration) time.Duration {
	if wait <= 0 {
		return 0
	}
	jittered := time.Duration(float64(wait) * (0.5 + mathrand.Float64()))
	if jittered > maxAutoReconnectWait {
		return maxAutoReconnectWait
	}
	if jittered < 0 {
		return 0
	}
	return jittered
}

func (p *Pool) dormantReconnectWait() time.Duration {
	return reconnectDormantMin + time.Duration(mathrand.Float64()*float64(reconnectDormantSpan))
}

func (p *Pool) acquireReconnectDial(ctx context.Context) bool {
	if p.dialSem == nil {
		return true
	}
	select {
	case p.dialSem <- struct{}{}:
		return true
	case <-ctx.Done():
		return false
	}
}

func (p *Pool) releaseReconnectDial() {
	if p.dialSem == nil {
		return
	}
	select {
	case <-p.dialSem:
	default:
	}
}

func (p *Pool) finishReconnectSuccessLocked(e *hostEntry) {
	if e == nil {
		return
	}
	e.reconnFailures = 0
	e.state.ReconnectFailures = 0
	e.state.AutoReconnectActive = false
	e.catchupOverflow = false
}

// detachReconnectLoop drops this goroutine's cancel after connectHost has returned.
// Cancelling earlier would abort the dial context still running inside connectHost.
// A newer loop (bumped reconnSeq) is left untouched.
func (p *Pool) detachReconnectLoop(hostID string, seq uint64) {
	p.mu.Lock()
	e, ok := p.hosts[hostID]
	var cancel context.CancelFunc
	if ok && e.reconnSeq == seq {
		cancel = e.reconnCancel
		e.reconnCancel = nil
		e.state.AutoReconnectActive = false
	}
	p.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func isMobileClientPlatform(platform string) bool {
	p := strings.ToLower(strings.TrimSpace(platform))
	switch p {
	case "mobile", "android", "ios":
		return true
	default:
		return strings.HasPrefix(p, "android/") || strings.HasPrefix(p, "ios/") || strings.Contains(p, "mobile")
	}
}

func clearCatchupQueueLocked(e *hostEntry) {
	if e == nil {
		return
	}
	e.catchupQueue = nil
	e.catchupQueueBytes = 0
	e.catchupOverflow = false
}

func noteCatchupQueueLocked(e *hostEntry, q []protocol.EventEnvelope) {
	if e == nil {
		return
	}
	e.catchupQueue = q
	n := 0
	for i := range q {
		n += len(q[i].Payload) + 64
	}
	e.catchupQueueBytes = n
}

// appendCatchupEventsLocked bounds the side queue used while a replay is in
// progress. Overflow drops the queue without moving localLastSeq; the owning
// replay loop must fetch again from that cursor. SyncTargetSeq still tracks
// the newest seq seen so progress UI does not go backwards.
func (p *Pool) appendCatchupEventsLocked(e *hostEntry, events []protocol.EventEnvelope) (overflowed bool) {
	if e == nil {
		return false
	}
	for _, ev := range events {
		if ev.Seq > e.state.SyncTargetSeq {
			e.state.SyncTargetSeq = ev.Seq
		}
		if e.catchupOverflow {
			overflowed = true
			continue
		}
		add := len(ev.Payload) + 64
		if len(e.catchupQueue) >= maxCatchupQueueEvents || e.catchupQueueBytes+add > maxCatchupQueueBytes {
			e.catchupQueue = nil
			e.catchupQueueBytes = 0
			e.catchupOverflow = true
			overflowed = true
			continue
		}
		e.catchupQueue = append(e.catchupQueue, ev)
		e.catchupQueueBytes += add
	}
	return overflowed
}

func (p *Pool) liveReorderGrace() time.Duration {
	if p.opts.LiveReorderGrace < 0 {
		return 0
	}
	if p.opts.LiveReorderGrace == 0 {
		return defaultLiveReorderGrace
	}
	return p.opts.LiveReorderGrace
}

func (p *Pool) resumeLagGrace() time.Duration {
	if p.opts.ResumeLagGrace < 0 {
		return 0
	}
	if p.opts.ResumeLagGrace == 0 {
		return defaultResumeLagGrace
	}
	return p.opts.ResumeLagGrace
}

func ensureDeliverMuLocked(e *hostEntry) *sync.Mutex {
	if e.deliverMu == nil {
		e.deliverMu = &sync.Mutex{}
	}
	return e.deliverMu
}

func (p *Pool) hostDeliverMu(hostID string, expectedConn *RPCConn) (*sync.Mutex, bool) {
	p.mu.RLock()
	e, ok := p.hosts[hostID]
	var mu *sync.Mutex
	if ok && (expectedConn == nil || e.conn == expectedConn) {
		mu = e.deliverMu
	}
	p.mu.RUnlock()
	if !ok || mu == nil {
		return nil, false
	}
	return mu, true
}

func (p *Pool) cancelReorderTimerLocked(e *hostEntry) {
	if e == nil {
		return
	}
	e.reorderGen++
	if e.reorderTimer != nil {
		e.reorderTimer.Stop()
		e.reorderTimer = nil
	}
}

func (p *Pool) cancelResumeLagTimerLocked(e *hostEntry) {
	if e == nil {
		return
	}
	e.resumeLagGen++
	if e.resumeLagTimer != nil {
		e.resumeLagTimer.Stop()
		e.resumeLagTimer = nil
	}
	e.resumeLagTargetSeq = 0
}

func (p *Pool) armReorderTimerLocked(hostID string, e *hostEntry, conn *RPCConn) {
	if e == nil || p.closed.Load() {
		return
	}
	grace := p.liveReorderGrace()
	if grace <= 0 {
		p.cancelReorderTimerLocked(e)
		return
	}
	p.cancelReorderTimerLocked(e)
	e.reorderGen++
	gen := e.reorderGen
	e.reorderTimer = time.AfterFunc(grace, func() {
		p.onReorderGraceExpired(hostID, conn, gen)
	})
}

func (p *Pool) armResumeLagTimerLocked(hostID string, e *hostEntry, conn *RPCConn, targetSeq uint64) {
	if e == nil || p.closed.Load() || targetSeq <= e.localLastSeq {
		return
	}
	if targetSeq > e.resumeLagTargetSeq {
		e.resumeLagTargetSeq = targetSeq
	}
	if e.resumeLagTimer != nil {
		return
	}
	grace := p.resumeLagGrace()
	if grace <= 0 {
		return
	}
	e.resumeLagGen++
	gen := e.resumeLagGen
	e.resumeLagTimer = time.AfterFunc(grace, func() {
		p.onResumeLagExpired(hostID, conn, gen)
	})
}

func syncTargetFromQueueLocked(e *hostEntry) {
	if e == nil {
		return
	}
	if e.localLastSeq > e.state.SyncTargetSeq {
		e.state.SyncTargetSeq = e.localLastSeq
	}
	for _, ev := range e.catchupQueue {
		if ev.Seq > e.state.SyncTargetSeq {
			e.state.SyncTargetSeq = ev.Seq
		}
	}
}

func (p *Pool) onReorderGraceExpired(hostID string, conn *RPCConn, gen uint64) {
	var (
		syncState    HostState
		needBackfill bool
	)
	p.mu.Lock()
	if !p.closed.Load() {
		if e, ok := p.hosts[hostID]; ok && e.conn == conn && e.reorderGen == gen && !e.catchingUp && !e.backfilling && len(e.catchupQueue) > 0 {
			e.reorderTimer = nil
			p.cancelResumeLagTimerLocked(e)
			syncTargetFromQueueLocked(e)
			e.catchingUp = true
			e.state.Phase = PhaseSyncingSeq
			e.backfilling = true
			needBackfill = true
			p.backfillWG.Add(1)
			syncState = cloneHostState(e.state)
		}
	}
	p.mu.Unlock()

	if needBackfill {
		p.emitPhaseAndSubscribers(syncState)
		go p.backfillGap(hostID, conn)
	}
}

func (p *Pool) onResumeLagExpired(hostID string, conn *RPCConn, gen uint64) {
	var (
		syncState    HostState
		needBackfill bool
	)
	p.mu.Lock()
	if !p.closed.Load() {
		if e, ok := p.hosts[hostID]; ok && e.conn == conn && e.resumeLagGen == gen && !e.catchingUp && !e.backfilling {
			target := e.resumeLagTargetSeq
			e.resumeLagTimer = nil
			e.resumeLagTargetSeq = 0
			if target > e.localLastSeq {
				p.cancelReorderTimerLocked(e)
				if target > e.state.SyncTargetSeq {
					e.state.SyncTargetSeq = target
				}
				syncTargetFromQueueLocked(e)
				e.catchingUp = true
				e.state.Phase = PhaseSyncingSeq
				e.backfilling = true
				needBackfill = true
				p.backfillWG.Add(1)
				syncState = cloneHostState(e.state)
			}
		}
	}
	p.mu.Unlock()

	if needBackfill {
		p.emitPhaseAndSubscribers(syncState)
		go p.backfillGap(hostID, conn)
	}
}

func (p *Pool) handleNotification(hostID string, conn *RPCConn, method string, params json.RawMessage) {
	switch method {
	case protocol.NotifyEvent:
		events, err := decodePushedEvents(params)
		if err != nil || len(events) == 0 {
			return
		}
		events = sortEventsBySeq(events)

		deliverMu, ok := p.hostDeliverMu(hostID, conn)
		if !ok {
			return
		}

		var (
			delivered    []protocol.EventEnvelope
			escalated    bool
			needBackfill bool
			syncState    HostState
		)
		deliverMu.Lock()
		p.mu.Lock()
		e, ok := p.hosts[hostID]
		if !ok || e.conn != conn {
			p.mu.Unlock()
			deliverMu.Unlock()
			return
		}
		if e.catchingUp {
			_ = p.appendCatchupEventsLocked(e, events)
			p.mu.Unlock()
			deliverMu.Unlock()
			return
		}

		merged := events
		if len(e.catchupQueue) > 0 {
			merged = make([]protocol.EventEnvelope, 0, len(e.catchupQueue)+len(events))
			merged = append(merged, e.catchupQueue...)
			merged = append(merged, events...)
		}

		var (
			remainder   []protocol.EventEnvelope
			gapDetected bool
		)
		prevLocalSeq := e.localLastSeq
		delivered, remainder, gapDetected = p.applyContiguousLocked(hostID, e, merged)
		if !gapDetected {
			clearCatchupQueueLocked(e)
			p.cancelReorderTimerLocked(e)
			if e.resumeLagTimer != nil && e.localLastSeq >= e.resumeLagTargetSeq {
				p.cancelResumeLagTimerLocked(e)
			}
			e.state.SyncTargetSeq = e.localLastSeq
		} else {
			gapSize := remainder[0].Seq - e.localLastSeq
			grace := p.liveReorderGrace()
			if grace > 0 && gapSize <= maxLiveReorderGap && len(remainder) <= maxLiveReorderQueueLen {
				noteCatchupQueueLocked(e, remainder)
				e.state.SyncTargetSeq = e.localLastSeq
				if e.reorderTimer == nil || e.localLastSeq > prevLocalSeq {
					p.armReorderTimerLocked(hostID, e, conn)
				}
				if e.resumeLagTimer != nil && e.localLastSeq >= e.resumeLagTargetSeq {
					p.cancelResumeLagTimerLocked(e)
				}
			} else {
				p.cancelReorderTimerLocked(e)
				p.cancelResumeLagTimerLocked(e)
				noteCatchupQueueLocked(e, remainder)
				if e.catchupQueueBytes > maxCatchupQueueBytes || len(e.catchupQueue) > maxCatchupQueueEvents {
					e.catchupQueue = nil
					e.catchupQueueBytes = 0
					e.catchupOverflow = true
				}
				syncTargetFromQueueLocked(e)
				e.catchingUp = true
				e.state.Phase = PhaseSyncingSeq
				if !e.backfilling && !p.closed.Load() {
					e.backfilling = true
					needBackfill = true
					p.backfillWG.Add(1)
				}
				syncState = cloneHostState(e.state)
				escalated = true
			}
		}
		p.mu.Unlock()

		for _, ev := range delivered {
			if p.opts.OnEvent != nil {
				p.opts.OnEvent(hostID, ev)
			}
		}
		deliverMu.Unlock()

		if escalated {
			p.emitPhaseAndSubscribers(syncState)
			if needBackfill {
				go p.backfillGap(hostID, conn)
			}
		} else if len(delivered) > 0 {
			p.notifySubscribersWithSource(hostID, PoolUpdateEvent)
		}

	case protocol.NotifyPTYExit:
		var exit PTYExitNotification
		if err := json.Unmarshal(params, &exit); err != nil || exit.PTYID == "" {
			return
		}
		p.mu.RLock()
		var pty *PTYConn
		if e, ok := p.hosts[hostID]; ok && e.conn == conn {
			pty = e.ptys[exit.PTYID]
		}
		p.mu.RUnlock()
		if pty != nil {
			pty.handleExit(exit.ExitCode)
		}

	case "pty.output", "pty.data":
		ptyID, data, ok := decodePTYRPCOutput(params)
		if !ok {
			return
		}
		p.mu.RLock()
		var pty *PTYConn
		if e, exists := p.hosts[hostID]; exists && e.conn == conn {
			pty = e.ptys[ptyID]
		}
		p.mu.RUnlock()
		if pty != nil {
			pty.deliverOutput(data)
		}

	case protocol.NotifyHarnessesUpdated:
		var payload protocol.HarnessesUpdatedPayload
		if err := json.Unmarshal(params, &payload); err != nil {
			return
		}
		updated := false
		p.mu.Lock()
		if e, ok := p.hosts[hostID]; ok && e.conn == conn {
			e.state.Harnesses = cloneHarnesses(payload.Harnesses)
			e.harnessesUpdatedOnConn = true
			updated = true
		}
		p.mu.Unlock()
		if updated {
			p.notifySubscribers()
		}

	case protocol.NotifyHarnessUpgradeUpdated:
		var payload protocol.HarnessUpgradeUpdatedPayload
		if err := json.Unmarshal(params, &payload); err != nil {
			return
		}
		updated := false
		p.mu.Lock()
		if e, ok := p.hosts[hostID]; ok && e.conn == conn {
			e.state.HarnessUpgrades = mergeHarnessUpgradeStates(e.state.HarnessUpgrades, payload.States, true)
			updated = true
		}
		p.mu.Unlock()
		if updated {
			p.notifySubscribers()
		}

	case protocol.NotifyRolesUpdated:
		var payload protocol.RolesUpdatedPayload
		if err := json.Unmarshal(params, &payload); err != nil {
			return
		}
		updated := false
		p.mu.Lock()
		if e, ok := p.hosts[hostID]; ok && e.conn == conn {
			e.state.Roles = cloneResolvedModelRoles(payload.Roles)
			e.rolesUpdatedOnConn = true
			updated = true
		}
		p.mu.Unlock()
		if updated {
			p.notifySubscribers()
		}

	case protocol.NotifyUsageQuotasUpdated:
		var payload protocol.UsageQuotasUpdatedPayload
		if err := json.Unmarshal(params, &payload); err != nil {
			return
		}
		trimmedHostID := strings.TrimSpace(hostID)
		updated := false
		p.mu.Lock()
		if e, ok := p.hosts[hostID]; ok && e.conn == conn {
			res := protocol.UsageQuotasResult{
				HostID:      trimmedHostID,
				Entries:     payload.Entries,
				Refreshing:  payload.Refreshing,
				GeneratedAt: payload.GeneratedAt,
			}
			normalizeUsageQuotasResult(&res, trimmedHostID, strings.TrimSpace(e.state.Host.Name))
			e.state.UsageQuotas = protocol.CloneUsageQuotasResult(&res)
			updated = true
		}
		p.mu.Unlock()
		if updated {
			p.notifySubscribers()
		}

	case protocol.NotifyProjectUpdated:
		var payload protocol.ProjectUpdatedPayload
		if err := json.Unmarshal(params, &payload); err != nil {
			return
		}
		if strings.TrimSpace(payload.Project.ID) == "" {
			return
		}
		trimmedHostID := strings.TrimSpace(hostID)
		if trimmedHostID != "" {
			payload.Project.HostID = trimmedHostID
		}
		updated := false
		p.mu.Lock()
		if e, ok := p.hosts[hostID]; ok && e.conn == conn {
			if existing, exists := p.proj.projects[payload.Project.ID]; exists {
				if payload.Project.WorkspaceKind == "" {
					payload.Project.WorkspaceKind = existing.WorkspaceKind
				}
				if payload.Project.SortOrder <= 0 && existing.SortOrder > 0 {
					payload.Project.SortOrder = existing.SortOrder
				}
			}
			p.proj.projects[payload.Project.ID] = payload.Project
			p.proj.projectHosts[payload.Project.ID] = trimmedHostID
			updated = true
		}
		p.mu.Unlock()
		if updated {
			p.notifySubscribers()
		}

	case protocol.NotifyProjectsReordered:
		var payload protocol.ProjectsReorderedPayload
		if err := json.Unmarshal(params, &payload); err != nil {
			return
		}
		trimmedHostID := strings.TrimSpace(hostID)
		updated := false
		p.mu.Lock()
		if e, ok := p.hosts[hostID]; ok && e.conn == conn {
			for i := range payload.Projects {
				proj := payload.Projects[i]
				if strings.TrimSpace(proj.ID) == "" {
					continue
				}
				if trimmedHostID != "" {
					proj.HostID = trimmedHostID
				}
				if existing, exists := p.proj.projects[proj.ID]; exists {
					if proj.WorkspaceKind == "" {
						proj.WorkspaceKind = existing.WorkspaceKind
					}
					if proj.IconHash == "" && existing.IconHash != "" {
						proj.IconPNGBase64 = existing.IconPNGBase64
						proj.IconHash = existing.IconHash
						proj.IconSource = existing.IconSource
					}
				}
				p.proj.projects[proj.ID] = proj
				p.proj.projectHosts[proj.ID] = trimmedHostID
				updated = true
			}
		}
		p.mu.Unlock()
		if updated {
			p.notifySubscribers()
		}

	case protocol.NotifyAppUpdateAvailable:
		var payload protocol.AppUpdateAvailablePayload
		if err := json.Unmarshal(params, &payload); err != nil {
			return
		}
		updated := false
		p.mu.Lock()
		if e, ok := p.hosts[hostID]; ok && e.conn == conn {
			e.state.HostedUpdates = cloneAppUpdateReleases(payload.Releases)
			e.state.UpdatesDir = strings.TrimSpace(payload.UpdatesDir)
			e.state.UpdatesURL = strings.TrimSpace(payload.UpdatesURL)
			updated = true
		}
		p.mu.Unlock()
		if updated {
			p.notifySubscribers()
		}

	case protocol.NotifyHeartbeat:
		var hb struct {
			CurrentSeq uint64 `json:"current_seq"`
			Reason     string `json:"reason"`
		}
		if len(params) > 0 {
			_ = json.Unmarshal(params, &hb)
		}
		if hb.CurrentSeq == 0 {
			return
		}
		var (
			needBackfill bool
			syncState    HostState
		)
		p.mu.Lock()
		if e, ok := p.hosts[hostID]; ok && e.conn == conn && !e.catchingUp && !e.backfilling && !p.closed.Load() && hb.CurrentSeq > e.localLastSeq {
			if hb.Reason == "dropped" || e.lastEventAt.IsZero() || time.Since(e.lastEventAt) >= heartbeatQuietLagWindow {
				p.cancelReorderTimerLocked(e)
				p.cancelResumeLagTimerLocked(e)
				if hb.CurrentSeq > e.state.SyncTargetSeq {
					e.state.SyncTargetSeq = hb.CurrentSeq
				}
				syncTargetFromQueueLocked(e)
				e.catchingUp = true
				e.state.Phase = PhaseSyncingSeq
				e.backfilling = true
				needBackfill = true
				p.backfillWG.Add(1)
				syncState = cloneHostState(e.state)
			}
		}
		p.mu.Unlock()
		if needBackfill {
			p.emitPhaseAndSubscribers(syncState)
			go p.backfillGap(hostID, conn)
		}
	}
}

func (p *Pool) applyContiguousLocked(
	hostID string,
	e *hostEntry,
	events []protocol.EventEnvelope,
) (delivered []protocol.EventEnvelope, remainder []protocol.EventEnvelope, gapDetected bool) {
	if len(events) == 0 {
		return nil, nil, false
	}
	sorted := sortEventsBySeq(events)
	p.proj.beginEventBatch()
	defer p.proj.endEventBatch()
	for i, ev := range sorted {
		if ev.Seq == 0 {
			p.proj.applyEvent(hostID, ev)
			delivered = append(delivered, ev)
			continue
		}
		if ev.Seq <= e.localLastSeq {
			continue
		}
		if ev.Seq > e.localLastSeq+1 {
			gapDetected = true
			for _, rem := range sorted[i:] {
				if rem.Seq > e.state.SyncTargetSeq {
					e.state.SyncTargetSeq = rem.Seq
				}
			}
			remainder = append([]protocol.EventEnvelope(nil), sorted[i:]...)
			break
		}
		p.proj.applyEvent(hostID, ev)
		e.localLastSeq = ev.Seq
		e.state.SyncLocalSeq = ev.Seq
		if ev.Seq > e.state.SyncTargetSeq {
			e.state.SyncTargetSeq = ev.Seq
		}
		delivered = append(delivered, ev)
	}
	if len(delivered) > 0 {
		e.lastEventAt = time.Now()
	}
	return delivered, remainder, gapDetected
}

// applyAuthoritativeReplayLocked applies an ordered page returned by a compacted
// authoritative store replay, safely crossing permanent sequence gaps left behind
// by cascading session/project deletes while preserving strict monotonic ordering.
func (p *Pool) applyAuthoritativeReplayLocked(
	hostID string,
	e *hostEntry,
	events []protocol.EventEnvelope,
) []protocol.EventEnvelope {
	if len(events) == 0 {
		return nil
	}
	sorted := sortEventsBySeq(events)
	delivered := make([]protocol.EventEnvelope, 0, len(sorted))
	p.proj.beginEventBatch()
	defer p.proj.endEventBatch()
	for _, ev := range sorted {
		if ev.Seq == 0 {
			p.proj.applyEvent(hostID, ev)
			delivered = append(delivered, ev)
			continue
		}
		if ev.Seq <= e.localLastSeq {
			continue
		}
		p.proj.applyEvent(hostID, ev)
		e.localLastSeq = ev.Seq
		e.state.SyncLocalSeq = ev.Seq
		if ev.Seq > e.state.SyncTargetSeq {
			e.state.SyncTargetSeq = ev.Seq
		}
		delivered = append(delivered, ev)
	}
	if len(delivered) > 0 {
		e.lastEventAt = time.Now()
	}
	return delivered
}

func (p *Pool) backfillGap(hostID string, conn *RPCConn) {
	defer p.backfillWG.Done()
	defer func() {
		if r := recover(); r != nil {
			_, _ = fmt.Fprintf(os.Stderr, "client: panic in backfillGap: %v\n%s\n", r, debug.Stack())
			p.mu.Lock()
			if e, exists := p.hosts[hostID]; exists && e.conn == conn {
				e.backfilling = false
			}
			p.mu.Unlock()
		}
	}()

	deliverMu, ok := p.hostDeliverMu(hostID, conn)
	if !ok {
		p.mu.Lock()
		if e, exists := p.hosts[hostID]; exists && e.conn == conn {
			e.backfilling = false
		}
		p.mu.Unlock()
		return
	}

	gapRetries := 0
	needReplay := true
	lastSyncEmitAt := time.Time{}

	for {
		var (
			preDelivered []protocol.EventEnvelope
			preGap       bool
			afterSeq     uint64
			preState     HostState
			exitLive     bool
			liveState    HostState
		)

		deliverMu.Lock()
		p.mu.Lock()
		if p.closed.Load() || p.bgCtx.Err() != nil {
			if e, ok := p.hosts[hostID]; ok && e.conn == conn {
				e.backfilling = false
			}
			p.mu.Unlock()
			deliverMu.Unlock()
			return
		}
		e, ok := p.hosts[hostID]
		if !ok || e.conn != conn {
			p.mu.Unlock()
			deliverMu.Unlock()
			return
		}

		preDelivered, e.catchupQueue, preGap = p.applyContiguousLocked(hostID, e, e.catchupQueue)
		noteCatchupQueueLocked(e, e.catchupQueue)
		if e.catchupOverflow {
			e.catchupOverflow = false
			needReplay = true
		}
		if !needReplay && !preGap && len(e.catchupQueue) == 0 {
			e.catchingUp = false
			e.backfilling = false
			e.state.Phase = PhaseLive
			e.state.Host.Connected = true
			p.finishReconnectSuccessLocked(e)
			e.state.LastError = nil
			e.state.SyncLocalSeq = e.localLastSeq
			e.state.SyncTargetSeq = e.localLastSeq
			p.cancelReorderTimerLocked(e)
			p.cancelResumeLagTimerLocked(e)
			liveState = cloneHostState(e.state)
			exitLive = true
			p.mu.Unlock()
		} else {
			afterSeq = e.localLastSeq
			preState = cloneHostState(e.state)
			p.mu.Unlock()
		}

		for _, ev := range preDelivered {
			if p.opts.OnEvent != nil {
				p.opts.OnEvent(hostID, ev)
			}
		}
		deliverMu.Unlock()

		if exitLive {
			p.emitPhaseAndSubscribers(liveState)
			return
		}

		if len(preDelivered) > 0 {
			now := time.Now()
			if lastSyncEmitAt.IsZero() || now.Sub(lastSyncEmitAt) >= syncProgressEmitInterval {
				lastSyncEmitAt = now
				p.emitPhaseAndSubscribers(preState)
			}
			gapRetries = 0
			if !needReplay && !preGap {
				continue
			}
		}

		callCtx, cancel := context.WithTimeout(p.bgCtx, 30*time.Second)
		var page protocol.ReplayEventsResult
		err := conn.Call(callCtx, protocol.MethodEventsReplay, protocol.ReplayEventsParams{
			AfterSeq: afterSeq,
			Limit:    backfillReplayLimit,
		}, &page)
		cancel()
		if err != nil {
			p.mu.Lock()
			e, ok := p.hosts[hostID]
			if p.closed.Load() || p.bgCtx.Err() != nil || !ok || e.conn != conn {
				if ok && e.conn == conn {
					e.backfilling = false
				}
				p.mu.Unlock()
				return
			}
			e.backfilling = false
			p.mu.Unlock()
			conn.ForceDisconnect(err)
			return
		}

		var (
			pageDelivered  []protocol.EventEnvelope
			queueDelivered []protocol.EventEnvelope
			pageGap        bool
			queueGap       bool
			pageAdvanced   bool
			postState      HostState
			caughtUp       bool
		)
		deliverMu.Lock()
		p.mu.Lock()
		e, ok = p.hosts[hostID]
		if !ok || e.conn != conn {
			p.mu.Unlock()
			deliverMu.Unlock()
			return
		}
		if page.CurrentSeq > e.state.SyncTargetSeq {
			e.state.SyncTargetSeq = page.CurrentSeq
		}
		prevLocalSeq := e.localLastSeq
		if page.Compacted {
			pageDelivered = p.applyAuthoritativeReplayLocked(hostID, e, page.Events)
			if !page.HasMore && page.CurrentSeq > e.localLastSeq {
				e.localLastSeq = page.CurrentSeq
				e.state.SyncLocalSeq = page.CurrentSeq
			}
		} else {
			pageDelivered, _, pageGap = p.applyContiguousLocked(hostID, e, page.Events)
		}
		pageAdvanced = len(pageDelivered) > 0 || e.localLastSeq > prevLocalSeq
		queueDelivered, e.catchupQueue, queueGap = p.applyContiguousLocked(hostID, e, e.catchupQueue)
		noteCatchupQueueLocked(e, e.catchupQueue)
		replayOverflow := e.catchupOverflow
		if replayOverflow {
			e.catchupOverflow = false
		}

		canHandoffTailToReorder := !page.HasMore && !pageGap && queueGap && !replayOverflow &&
			len(e.catchupQueue) > 0 &&
			len(e.catchupQueue) <= maxLiveReorderQueueLen &&
			(page.CurrentSeq > 0 || e.localLastSeq == 0) &&
			e.catchupQueue[0].Seq > page.CurrentSeq &&
			e.catchupQueue[0].Seq-e.localLastSeq <= maxLiveReorderGap &&
			p.liveReorderGrace() > 0
		caughtUp = (!page.HasMore && !pageGap && !queueGap && len(e.catchupQueue) == 0 && !replayOverflow) || canHandoffTailToReorder
		if caughtUp {
			e.catchingUp = false
			e.backfilling = false
			e.state.Phase = PhaseLive
			e.state.Host.Connected = true
			p.finishReconnectSuccessLocked(e)
			e.state.LastError = nil
			e.state.SyncLocalSeq = e.localLastSeq
			e.state.SyncTargetSeq = e.localLastSeq
			if canHandoffTailToReorder {
				p.armReorderTimerLocked(hostID, e, conn)
			} else {
				p.cancelReorderTimerLocked(e)
			}
			if e.resumeLagTimer != nil && e.localLastSeq >= e.resumeLagTargetSeq {
				p.cancelResumeLagTimerLocked(e)
			}
			liveState = cloneHostState(e.state)
			p.mu.Unlock()
		} else {
			needReplay = pageGap || queueGap || page.HasMore || len(e.catchupQueue) > 0
			postState = cloneHostState(e.state)
			p.mu.Unlock()
		}

		for _, ev := range pageDelivered {
			if p.opts.OnEvent != nil {
				p.opts.OnEvent(hostID, ev)
			}
		}
		for _, ev := range queueDelivered {
			if p.opts.OnEvent != nil {
				p.opts.OnEvent(hostID, ev)
			}
		}
		deliverMu.Unlock()

		if caughtUp {
			p.emitPhaseAndSubscribers(liveState)
			return
		}

		if len(pageDelivered) > 0 || len(queueDelivered) > 0 || pageAdvanced || replayOverflow {
			now := time.Now()
			if lastSyncEmitAt.IsZero() || now.Sub(lastSyncEmitAt) >= syncProgressEmitInterval {
				lastSyncEmitAt = now
				p.emitPhaseAndSubscribers(postState)
			}
			gapRetries = 0
			continue
		}
		if len(preDelivered) > 0 {
			gapRetries = 0
			continue
		}

		gapRetries++
		if gapRetries > maxSeqGapRetries {
			p.mu.Lock()
			e, ok := p.hosts[hostID]
			if p.closed.Load() || !ok || e.conn != conn {
				if ok && e.conn == conn {
					e.backfilling = false
				}
				p.mu.Unlock()
				return
			}
			e.backfilling = false
			gapErr := fmt.Errorf("client: persistent event sequence gap on host %s at seq %d", hostID, e.localLastSeq+1)
			p.mu.Unlock()
			conn.ForceDisconnect(gapErr)
			return
		}
		if err := sleepWithContext(p.bgCtx, time.Duration(gapRetries)*50*time.Millisecond); err != nil {
			p.mu.Lock()
			if e, ok := p.hosts[hostID]; ok && e.conn == conn {
				e.backfilling = false
			}
			p.mu.Unlock()
			return
		}
	}
}

// DisconnectHost cleanly closes the active connection for hostID while retaining its
// host registration and projected state.
func (p *Pool) DisconnectHost(hostID string) error {
	p.mu.Lock()
	e, ok := p.hosts[hostID]
	if !ok {
		p.mu.Unlock()
		return protocol.NewRPCError(protocol.CodeNotFound, protocol.ErrInvalidParams, "unknown host", map[string]any{"host_id": hostID})
	}
	e.manualDisconnect = true
	e.immediateNextReconnect = false
	p.cancelReconnectLocked(e)
	p.cancelReorderTimerLocked(e)
	p.cancelResumeLagTimerLocked(e)
	activeDialCancel := e.activeDialCancel
	if e.activeDialAborted != nil {
		e.activeDialAborted.Store(true)
	}
	e.activeDialCancel = nil
	e.activeDialAborted = nil
	e.activeDialStartedAt = time.Time{}
	e.activeConnectStartedAt = time.Time{}
	prevPhase := e.state.Phase
	conn := e.conn
	e.conn = nil
	e.probeInFlight = false
	e.probeConn = nil
	e.harnessesUpdatedOnConn = false
	e.rolesUpdatedOnConn = false
	e.catchingUp = false
	e.backfilling = false
	e.lastEventAt = time.Time{}
	clearCatchupQueueLocked(e)
	e.state.Phase = PhaseDisconnected
	e.state.Host.Connected = false
	e.reconnFailures = 0
	e.state.ReconnectFailures = 0
	st := cloneHostState(e.state)

	ptys := make([]*PTYConn, 0, len(e.ptys))
	for _, pty := range e.ptys {
		ptys = append(ptys, pty)
	}
	clear(e.ptys)
	p.mu.Unlock()

	if activeDialCancel != nil {
		activeDialCancel()
	}

	for _, pty := range ptys {
		_ = pty.Close()
	}
	var err error
	if conn != nil {
		if prevPhase != PhaseLive {
			err = conn.CloseNow()
		} else {
			err = conn.Close()
		}
	}
	p.emitPhaseAndSubscribers(st)
	return err
}

// RemoveHost disconnects and removes hostID from the pool.
func (p *Pool) RemoveHost(hostID string) error {
	_ = p.DisconnectHost(hostID)
	trimmedHostID := strings.TrimSpace(hostID)
	p.mu.Lock()
	delete(p.hosts, hostID)
	for i, id := range p.hostOrder {
		if id == hostID {
			p.hostOrder = append(p.hostOrder[:i], p.hostOrder[i+1:]...)
			break
		}
	}
	delete(p.proj.peerPolicies, trimmedHostID)
	delete(p.proj.peerPolicyExplicit, trimmedHostID)

	hostProjects := make(map[string]struct{})
	for pid := range p.proj.projects {
		if p.proj.projectBelongsToHost(pid, trimmedHostID) {
			hostProjects[pid] = struct{}{}
		}
	}
	for pid, owner := range p.proj.projectHosts {
		if strings.TrimSpace(owner) == trimmedHostID {
			hostProjects[pid] = struct{}{}
		}
	}

	removedWorktreeFiles := false
	for pid := range hostProjects {
		p.proj.cleanupProjectPeerState(pid)
		if wts, ok := p.proj.worktrees[pid]; ok {
			for _, wt := range wts {
				if _, hadFiles := p.proj.worktreeFiles[wt.ID]; hadFiles {
					delete(p.proj.worktreeFiles, wt.ID)
					removedWorktreeFiles = true
				}
				delete(p.proj.diffs, wt.ID)
			}
		}
		projFilesKey := worktreeFilesCacheKey(pid, "")
		if _, hadFiles := p.proj.worktreeFiles[projFilesKey]; hadFiles {
			delete(p.proj.worktreeFiles, projFilesKey)
			removedWorktreeFiles = true
		}
		delete(p.proj.worktrees, pid)
		delete(p.proj.branches, pid)
		delete(p.proj.projects, pid)
		delete(p.proj.projectHosts, pid)
	}
	if removedWorktreeFiles {
		p.proj.bumpWorktreeFilesRev()
	}

	evictSessions := make(map[string]struct{})
	for sid, sess := range p.proj.sessions {
		if strings.TrimSpace(sess.HostID) == trimmedHostID {
			evictSessions[sid] = struct{}{}
			continue
		}
		if _, belongs := hostProjects[strings.TrimSpace(sess.ProjectID)]; belongs {
			evictSessions[sid] = struct{}{}
		}
	}
	for sid, owner := range p.proj.approvalHosts {
		if strings.TrimSpace(owner) == trimmedHostID {
			evictSessions[sid] = struct{}{}
		}
	}
	for sid, owner := range p.proj.archivedTimelineHosts {
		if strings.TrimSpace(owner) == trimmedHostID {
			evictSessions[sid] = struct{}{}
		}
	}
	for _, sid := range p.proj.archivedTimelineOrder {
		if strings.TrimSpace(p.proj.archivedTimelineHosts[sid]) == trimmedHostID {
			evictSessions[sid] = struct{}{}
		}
	}
	for msgID, rec := range p.proj.optimistic {
		if rec == nil || strings.TrimSpace(rec.hostID) == trimmedHostID {
			if rec != nil && strings.TrimSpace(rec.msg.SessionID) != "" {
				if _, active := p.proj.sessions[rec.msg.SessionID]; !active {
					evictSessions[rec.msg.SessionID] = struct{}{}
				}
			}
			delete(p.proj.optimistic, msgID)
		}
	}
	for sid := range evictSessions {
		p.proj.evictSessionProjection(sid)
	}
	p.mu.Unlock()
	p.notifySubscribers()
	return nil
}

// Close shuts down all active host and PTY connections in the pool.
func (p *Pool) Close() error {
	p.closed.Store(true)
	if p.bgCancel != nil {
		p.bgCancel()
	}

	p.mu.RLock()
	ids := append([]string(nil), p.hostOrder...)
	p.mu.RUnlock()

	var errs []error
	for _, id := range ids {
		if err := p.DisconnectHost(id); err != nil {
			errs = append(errs, err)
		}
	}
	p.reconnWG.Wait()
	p.backfillWG.Wait()
	p.probeWG.Wait()
	return errors.Join(errs...)
}

func (p *Pool) activeConn(hostID string) (*RPCConn, error) {
	p.mu.RLock()
	e, ok := p.hosts[hostID]
	var conn *RPCConn
	if ok {
		conn = e.conn
	}
	p.mu.RUnlock()

	if !ok {
		return nil, protocol.NewRPCError(protocol.CodeNotFound, protocol.ErrInvalidParams, "unknown host", map[string]any{"host_id": hostID})
	}
	if conn == nil {
		return nil, protocol.NewRPCError(protocol.CodeRelayError, protocol.ErrRelayUnreachable, "host is disconnected", map[string]any{"host_id": hostID})
	}
	return conn, nil
}

func (p *Pool) collectHostStatesLocked() []HostState {
	out := make([]HostState, 0, len(p.hostOrder))
	for _, id := range p.hostOrder {
		if e, ok := p.hosts[id]; ok {
			out = append(out, e.state)
		}
	}
	return out
}

// -----------------------------------------------------------------------------
// Typed JSON-RPC 2.0 Wrappers
// -----------------------------------------------------------------------------

// ListProjects fetches all projects tracked on hostID and updates projected state.
func (p *Pool) ListProjects(ctx context.Context, hostID string) ([]protocol.Project, error) {
	conn, err := p.activeConn(hostID)
	if err != nil {
		return nil, err
	}
	var raw json.RawMessage
	if err := conn.Call(ctx, protocol.MethodProjectList, map[string]any{}, &raw); err != nil {
		return nil, err
	}
	list, err := decodeSliceOrWrapped[protocol.Project](raw, "projects")
	if err != nil {
		return nil, err
	}

	newIDs := make(map[string]struct{}, len(list))
	trimmedHostID := strings.TrimSpace(hostID)
	for i := range list {
		// Scope every project returned by this connection to the Pool's canonical hostID
		// so remote daemons reporting self-ID "local" never orphan host lookups on desktop/mobile.
		if trimmedHostID != "" {
			list[i].HostID = trimmedHostID
		}
		if list[i].ID != "" {
			newIDs[list[i].ID] = struct{}{}
		}
	}

	p.mu.Lock()
	for pid := range p.proj.projects {
		if p.proj.projectBelongsToHost(pid, hostID) {
			delete(p.proj.projects, pid)
			if _, stillPresent := newIDs[pid]; !stillPresent {
				delete(p.proj.projectHosts, pid)
				p.proj.cleanupProjectPeerState(pid)
			}
		}
	}
	for i := range list {
		p.proj.projects[list[i].ID] = list[i]
		p.proj.projectHosts[list[i].ID] = strings.TrimSpace(hostID)
	}
	p.mu.Unlock()
	p.notifyHostHydrationAware(hostID)
	p.syncHostPeerPolicyBestEffort(ctx, hostID)
	for _, proj := range list {
		p.syncProjectPeersBestEffort(ctx, hostID, proj.ID)
	}
	return list, nil
}

// OpenProject opens or registers a repository root path on hostID.
func (p *Pool) OpenProject(ctx context.Context, hostID, rootPath, name string) (protocol.Project, error) {
	conn, err := p.activeConn(hostID)
	if err != nil {
		return protocol.Project{}, err
	}
	var raw json.RawMessage
	params := map[string]any{
		"root_path": rootPath,
		"path":      rootPath,
	}
	if strings.TrimSpace(name) != "" {
		params["name"] = strings.TrimSpace(name)
	}
	if err := conn.Call(ctx, protocol.MethodProjectOpen, params, &raw); err != nil {
		return protocol.Project{}, err
	}
	var proj protocol.Project
	if err := decodeSingleOrWrapped(raw, "project", &proj); err != nil {
		return protocol.Project{}, err
	}
	var wrapped struct {
		Worktrees []protocol.WorktreeInfo `json:"worktrees"`
		Projects  []protocol.Project      `json:"projects"`
	}
	_ = json.Unmarshal(raw, &wrapped)
	trimmedHostID := strings.TrimSpace(hostID)
	if trimmedHostID != "" {
		proj.HostID = trimmedHostID
	}
	if proj.ID != "" {
		p.mu.Lock()
		if len(wrapped.Projects) > 0 {
			for i := range wrapped.Projects {
				item := wrapped.Projects[i]
				if strings.TrimSpace(item.ID) == "" {
					continue
				}
				if trimmedHostID != "" {
					item.HostID = trimmedHostID
				}
				if existing, exists := p.proj.projects[item.ID]; exists {
					if item.WorkspaceKind == "" {
						item.WorkspaceKind = existing.WorkspaceKind
					}
					if item.IconHash == "" && existing.IconHash != "" {
						item.IconPNGBase64 = existing.IconPNGBase64
						item.IconHash = existing.IconHash
						item.IconSource = existing.IconSource
					}
				}
				p.proj.projects[item.ID] = item
				p.proj.projectHosts[item.ID] = trimmedHostID
				if item.ID == proj.ID {
					proj = item
				}
			}
		} else {
			_, existed := p.proj.projects[proj.ID]
			if !existed && proj.SortOrder == 1 {
				hasOrderOneCollision := false
				for id, existing := range p.proj.projects {
					if id == proj.ID {
						continue
					}
					if strings.TrimSpace(existing.HostID) == trimmedHostID && existing.SortOrder == 1 {
						hasOrderOneCollision = true
						break
					}
				}
				if hasOrderOneCollision {
					for id, existing := range p.proj.projects {
						if id == proj.ID {
							continue
						}
						if strings.TrimSpace(existing.HostID) == trimmedHostID && existing.SortOrder >= 1 {
							existing.SortOrder++
							p.proj.projects[id] = existing
						}
					}
				}
			}
			if existing, exists := p.proj.projects[proj.ID]; exists {
				if proj.WorkspaceKind == "" {
					proj.WorkspaceKind = existing.WorkspaceKind
				}
				if proj.SortOrder <= 0 && existing.SortOrder > 0 {
					proj.SortOrder = existing.SortOrder
				}
				if proj.IconHash == "" && existing.IconHash != "" {
					proj.IconPNGBase64 = existing.IconPNGBase64
					proj.IconHash = existing.IconHash
					proj.IconSource = existing.IconSource
				}
			}
			p.proj.projects[proj.ID] = proj
			p.proj.projectHosts[proj.ID] = trimmedHostID
		}
		if wrapped.Worktrees != nil {
			wts := slices.Clone(wrapped.Worktrees)
			if !proj.IsGit() {
				for i := range wts {
					wts[i].Branch = ""
					wts[i].BaseBranch = ""
					wts[i].HeadCommit = ""
					wts[i].Additions = 0
					wts[i].Deletions = 0
					wts[i].ChangedFiles = 0
					wts[i].Dirty = false
				}
			}
			p.proj.worktrees[proj.ID] = wts
		}
		if !proj.IsGit() {
			delete(p.proj.branches, proj.ID)
		}
		p.mu.Unlock()
		p.notifySubscribers()

		syncCtx, syncCancel := context.WithTimeout(ctx, 2*time.Second)
		var syncWG sync.WaitGroup
		if proj.IsGit() {
			syncWG.Add(1)
			go func() {
				defer syncWG.Done()
				defer recoverBackgroundPanic("syncBranchesBestEffort")
				p.syncBranchesBestEffort(syncCtx, hostID, proj.ID)
			}()
		}
		syncWG.Add(1)
		go func() {
			defer syncWG.Done()
			defer recoverBackgroundPanic("syncProjectPeersBestEffort")
			p.syncProjectPeersBestEffort(syncCtx, hostID, proj.ID)
		}()
		syncWG.Wait()
		syncCancel()
	}
	return proj, nil
}

// RemoveProject removes projectID from hostID.
func (p *Pool) RemoveProject(ctx context.Context, hostID, projectID string) error {
	conn, err := p.activeConn(hostID)
	if err != nil {
		return err
	}
	if err := conn.Call(ctx, protocol.MethodProjectRemove, map[string]any{
		"project_id": projectID,
		"id":         projectID,
	}, nil); err != nil {
		return err
	}
	p.mu.Lock()
	delete(p.proj.projects, projectID)
	delete(p.proj.projectHosts, projectID)
	if wts, ok := p.proj.worktrees[projectID]; ok {
		for _, wt := range wts {
			delete(p.proj.worktreeFiles, wt.ID)
			delete(p.proj.diffs, wt.ID)
		}
	}
	delete(p.proj.worktreeFiles, worktreeFilesCacheKey(projectID, ""))
	p.proj.bumpWorktreeFilesRev()
	delete(p.proj.worktrees, projectID)
	delete(p.proj.branches, projectID)
	trimmedProjID := strings.TrimSpace(projectID)
	var projSessions []string
	for sid, sess := range p.proj.sessions {
		if strings.TrimSpace(sess.ProjectID) == trimmedProjID {
			projSessions = append(projSessions, sid)
		}
	}
	for _, sid := range projSessions {
		p.proj.evictSessionProjection(sid)
	}
	p.proj.cleanupProjectPeerState(projectID)
	p.mu.Unlock()
	p.notifySubscribers()
	return nil
}

// ReorderProjects persists manual project ordering for hostID via project.reorder
// and updates projected state with the authoritative ordered project records.
func (p *Pool) ReorderProjects(ctx context.Context, hostID string, projectIDs []string) ([]protocol.Project, error) {
	conn, err := p.activeConn(hostID)
	if err != nil {
		return nil, err
	}
	cleanIDs := make([]string, 0, len(projectIDs))
	seen := make(map[string]struct{}, len(projectIDs))
	for _, raw := range projectIDs {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		cleanIDs = append(cleanIDs, id)
	}
	if len(cleanIDs) == 0 {
		return nil, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "project_ids is required", nil)
	}

	var raw json.RawMessage
	if err := conn.Call(ctx, protocol.MethodProjectReorder, protocol.ProjectReorderParams{
		ProjectIDs: cleanIDs,
	}, &raw); err != nil {
		return nil, err
	}
	list, err := decodeSliceOrWrapped[protocol.Project](raw, "projects")
	if err != nil {
		return nil, err
	}

	trimmedHostID := strings.TrimSpace(hostID)
	for i := range list {
		if trimmedHostID != "" {
			list[i].HostID = trimmedHostID
		}
	}

	p.mu.Lock()
	for i := range list {
		if strings.TrimSpace(list[i].ID) == "" {
			continue
		}
		if existing, ok := p.proj.projects[list[i].ID]; ok {
			if list[i].WorkspaceKind == "" && existing.WorkspaceKind != "" {
				list[i].WorkspaceKind = existing.WorkspaceKind
			}
			if list[i].IconHash == "" && existing.IconHash != "" {
				list[i].IconPNGBase64 = existing.IconPNGBase64
				list[i].IconHash = existing.IconHash
				list[i].IconSource = existing.IconSource
			}
		}
		p.proj.projects[list[i].ID] = list[i]
		p.proj.projectHosts[list[i].ID] = trimmedHostID
	}
	p.mu.Unlock()
	p.notifySubscribers()
	return list, nil
}

// BrowseProjectDirs lists direct subdirectories on hostID for selecting a folder or Git repository.
func (p *Pool) BrowseProjectDirs(
	ctx context.Context,
	hostID string,
	params protocol.BrowseProjectDirsParams,
) (protocol.BrowseProjectDirsResult, error) {
	conn, err := p.activeConn(hostID)
	if err != nil {
		return protocol.BrowseProjectDirsResult{}, err
	}
	var res protocol.BrowseProjectDirsResult
	if err := conn.Call(ctx, protocol.MethodProjectBrowseDirs, params, &res); err != nil {
		return protocol.BrowseProjectDirsResult{}, err
	}
	if res.Roots == nil {
		res.Roots = []protocol.ProjectBrowseRoot{}
	}
	if res.Entries == nil {
		res.Entries = []protocol.ProjectDirEntry{}
	}
	return res, nil
}

// ListBranches fetches Git branches belonging to projectID on hostID and updates projected state.
func (p *Pool) ListBranches(ctx context.Context, hostID, projectID string) ([]protocol.BranchRef, error) {
	p.mu.RLock()
	isGit := p.proj.projectIsGitLocked(projectID)
	p.mu.RUnlock()
	if !isGit {
		p.mu.Lock()
		delete(p.proj.branches, projectID)
		p.mu.Unlock()
		return []protocol.BranchRef{}, nil
	}
	conn, err := p.activeConn(hostID)
	if err != nil {
		return nil, err
	}
	var raw json.RawMessage
	if err := conn.Call(ctx, protocol.MethodWorktreeBranches, map[string]any{
		"project_id": projectID,
	}, &raw); err != nil {
		return nil, err
	}
	list, err := decodeSliceOrWrapped[protocol.BranchRef](raw, "branches")
	if err != nil {
		return nil, err
	}

	p.mu.Lock()
	p.proj.branches[projectID] = slices.Clone(list)
	p.mu.Unlock()
	p.notifyHostHydrationAware(hostID)
	return list, nil
}

func worktreeFilesCacheKey(projectID, worktreeID string) string {
	if wtID := strings.TrimSpace(worktreeID); wtID != "" {
		return wtID
	}
	if projID := strings.TrimSpace(projectID); projID != "" {
		return "project:" + projID
	}
	return ""
}

// ListWorktreeFiles fetches normalized relative file paths within a project or worktree
// on hostID for @ file-mention autocomplete. When params.Query is empty (full workspace
// index fetch), the resulting files are stored in projected WorktreeFiles and subscribers
// are notified.
func (p *Pool) ListWorktreeFiles(
	ctx context.Context,
	hostID string,
	params protocol.ListWorktreeFilesParams,
) (protocol.ListWorktreeFilesResult, error) {
	conn, err := p.activeConn(hostID)
	if err != nil {
		return protocol.ListWorktreeFilesResult{}, err
	}
	var res protocol.ListWorktreeFilesResult
	if err := conn.Call(ctx, protocol.MethodWorktreeFiles, params, &res); err != nil {
		return protocol.ListWorktreeFilesResult{}, err
	}
	if res.WorktreeID == "" {
		res.WorktreeID = strings.TrimSpace(params.WorktreeID)
	}
	if res.Files == nil {
		res.Files = []string{}
	}

	if strings.TrimSpace(params.Query) == "" {
		cacheKey := worktreeFilesCacheKey(params.ProjectID, res.WorktreeID)
		if cacheKey != "" {
			p.mu.Lock()
			p.proj.SetWorktreeFiles(cacheKey, res.Files)
			p.mu.Unlock()
			p.notifySubscribers()
		}
	}
	res.Files = slices.Clone(res.Files)
	return res, nil
}

func (p *Pool) syncBranchesBestEffort(ctx context.Context, hostID, projectID string) {
	if strings.TrimSpace(projectID) == "" {
		return
	}
	if _, err := p.ListBranches(ctx, hostID, projectID); err != nil {
		// Opportunistic sync: ignore MethodNotFound / unsupported / transient errors cleanly.
		_ = err
	}
}

// ListWorktrees fetches Git worktrees belonging to projectID on hostID.
func (p *Pool) ListWorktrees(ctx context.Context, hostID, projectID string) ([]protocol.WorktreeInfo, error) {
	conn, err := p.activeConn(hostID)
	if err != nil {
		return nil, err
	}
	var raw json.RawMessage
	if err := conn.Call(ctx, protocol.MethodWorktreeList, map[string]any{
		"project_id": projectID,
	}, &raw); err != nil {
		return nil, err
	}
	list, err := decodeSliceOrWrapped[protocol.WorktreeInfo](raw, "worktrees")
	if err != nil {
		return nil, err
	}

	presentWTs := make(map[string]struct{}, len(list))
	for _, wt := range list {
		if id := strings.TrimSpace(wt.ID); id != "" {
			presentWTs[id] = struct{}{}
		}
	}

	p.mu.Lock()
	removedWorktreeFiles := false
	if prevList, ok := p.proj.worktrees[projectID]; ok {
		for _, oldWT := range prevList {
			oldID := strings.TrimSpace(oldWT.ID)
			if oldID == "" {
				continue
			}
			if _, stillPresent := presentWTs[oldID]; !stillPresent {
				delete(p.proj.diffs, oldID)
				if _, hadFiles := p.proj.worktreeFiles[oldID]; hadFiles {
					delete(p.proj.worktreeFiles, oldID)
					removedWorktreeFiles = true
				}
			}
		}
	}
	if removedWorktreeFiles {
		p.proj.bumpWorktreeFilesRev()
	}
	isGit := p.proj.projectIsGitLocked(projectID)
	clonedWTs := slices.Clone(list)
	if !isGit {
		for i := range clonedWTs {
			clonedWTs[i].Branch = ""
			clonedWTs[i].BaseBranch = ""
			clonedWTs[i].HeadCommit = ""
			clonedWTs[i].Additions = 0
			clonedWTs[i].Deletions = 0
			clonedWTs[i].ChangedFiles = 0
			clonedWTs[i].Dirty = false
		}
		delete(p.proj.branches, projectID)
	}
	p.proj.worktrees[projectID] = clonedWTs
	p.mu.Unlock()
	p.notifyHostHydrationAware(hostID)
	if isGit {
		p.syncBranchesBestEffort(ctx, hostID, projectID)
	}
	return clonedWTs, nil
}

// CreateWorktree creates a new isolated Git worktree on hostID.
func (p *Pool) CreateWorktree(ctx context.Context, hostID string, params CreateWorktreeParams) (protocol.WorktreeInfo, error) {
	conn, err := p.activeConn(hostID)
	if err != nil {
		return protocol.WorktreeInfo{}, err
	}
	if strings.TrimSpace(params.WorktreeDir) == "" && strings.TrimSpace(params.Path) != "" {
		params.WorktreeDir = strings.TrimSpace(params.Path)
	}
	if strings.TrimSpace(params.BaseRef) == "" && strings.TrimSpace(params.BaseBranch) != "" {
		params.BaseRef = strings.TrimSpace(params.BaseBranch)
	}
	var raw json.RawMessage
	if err := conn.Call(ctx, protocol.MethodWorktreeCreate, params, &raw); err != nil {
		return protocol.WorktreeInfo{}, err
	}
	var wt protocol.WorktreeInfo
	if err := decodeSingleOrWrapped(raw, "worktree", &wt); err != nil {
		return protocol.WorktreeInfo{}, err
	}
	if wt.ProjectID == "" {
		wt.ProjectID = params.ProjectID
	}
	if wt.ProjectID != "" && wt.ID != "" {
		p.mu.Lock()
		list := slices.Clone(p.proj.worktrees[wt.ProjectID])
		replaced := false
		for i := range list {
			if list[i].ID == wt.ID {
				list[i] = wt
				replaced = true
				break
			}
		}
		if !replaced {
			list = append(list, wt)
		}
		p.proj.worktrees[wt.ProjectID] = list
		p.mu.Unlock()
		p.notifySubscribers()
		p.syncBranchesBestEffort(ctx, hostID, wt.ProjectID)
	}
	return wt, nil
}

// DiffWorktree fetches the unified patch diff for worktreeID on hostID.
func (p *Pool) DiffWorktree(ctx context.Context, hostID, worktreeID string) (protocol.DiffUpdatedPayload, error) {
	p.mu.RLock()
	isGit := p.proj.worktreeIsGitLocked(worktreeID)
	p.mu.RUnlock()
	if !isGit {
		return protocol.DiffUpdatedPayload{WorktreeID: worktreeID}, nil
	}
	conn, err := p.activeConn(hostID)
	if err != nil {
		return protocol.DiffUpdatedPayload{}, err
	}
	var diff protocol.DiffUpdatedPayload
	if err := conn.Call(ctx, protocol.MethodWorktreeDiff, map[string]any{
		"worktree_id": worktreeID,
	}, &diff); err != nil {
		return protocol.DiffUpdatedPayload{}, err
	}
	if diff.WorktreeID == "" {
		diff.WorktreeID = worktreeID
	}
	add, del := summarizeDiffTotals(diff)
	dirty := diff.Patch != "" || len(diff.Files) > 0
	p.mu.Lock()
	p.proj.diffs[worktreeID] = cloneDiffPayload(diff)
	for sid, sess := range p.proj.sessions {
		if sess.HostID == hostID && sess.WorktreeID == worktreeID {
			p.proj.diffs[sid] = cloneDiffPayload(diff)
			sess.Additions = add
			sess.Deletions = del
			p.proj.sessions[sid] = sess
			p.proj.bumpSessionRev(sid)
		}
	}
	p.proj.bumpWorktreeSessionsRev(worktreeID)
	for projID, list := range p.proj.worktrees {
		for i := range list {
			if list[i].ID == worktreeID {
				updated := slices.Clone(list)
				updated[i].Additions = add
				updated[i].Deletions = del
				updated[i].ChangedFiles = len(diff.Files)
				updated[i].Dirty = dirty
				p.proj.worktrees[projID] = updated
				break
			}
		}
	}
	p.mu.Unlock()
	p.notifyHostHydrationAware(hostID)
	return diff, nil
}

// ApplyHunk applies a unified patch hunk forward to worktreeID on hostID.
func (p *Pool) ApplyHunk(ctx context.Context, hostID, worktreeID, patch string) error {
	conn, err := p.activeConn(hostID)
	if err != nil {
		return err
	}
	return conn.Call(ctx, protocol.MethodWorktreeApplyHunk, map[string]any{
		"worktree_id": worktreeID,
		"patch":       patch,
	}, nil)
}

// RevertHunk reverse-applies (reverts) a unified patch hunk on worktreeID.
func (p *Pool) RevertHunk(ctx context.Context, hostID, worktreeID, patch string) error {
	conn, err := p.activeConn(hostID)
	if err != nil {
		return err
	}
	return conn.Call(ctx, protocol.MethodWorktreeRevertHunk, map[string]any{
		"worktree_id": worktreeID,
		"patch":       patch,
	}, nil)
}

// MergeWorktree performs a linear squash or rebase+fast-forward merge on hostID.
func (p *Pool) MergeWorktree(ctx context.Context, hostID string, params MergeWorktreeParams) error {
	_, err := p.MergeWorktreeRaw(ctx, hostID, params)
	return err
}

// MergeWorktreeRaw performs a linear squash or rebase+fast-forward merge on hostID
// and returns the raw JSON result object reported by skeind.
func (p *Pool) MergeWorktreeRaw(ctx context.Context, hostID string, params MergeWorktreeParams) (json.RawMessage, error) {
	conn, err := p.activeConn(hostID)
	if err != nil {
		return nil, err
	}
	var raw json.RawMessage
	if err := conn.Call(ctx, protocol.MethodWorktreeMerge, params, &raw); err != nil {
		return nil, err
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return json.RawMessage(`{"merged":true}`), nil
	}
	return trimmed, nil
}

// RemoveWorktree removes worktreeID (and optionally deletes its branch) on hostID.
func (p *Pool) RemoveWorktree(ctx context.Context, hostID, projectID, worktreeID string, deleteBranch bool) error {
	conn, err := p.activeConn(hostID)
	if err != nil {
		return err
	}
	if err := conn.Call(ctx, protocol.MethodWorktreeRemove, map[string]any{
		"project_id":    projectID,
		"worktree_id":   worktreeID,
		"delete_branch": deleteBranch,
	}, nil); err != nil {
		return err
	}
	p.mu.Lock()
	if list, ok := p.proj.worktrees[projectID]; ok {
		for i := range list {
			if list[i].ID == worktreeID {
				updated := make([]protocol.WorktreeInfo, 0, len(list)-1)
				updated = append(updated, list[:i]...)
				updated = append(updated, list[i+1:]...)
				p.proj.worktrees[projectID] = updated
				break
			}
		}
	}
	delete(p.proj.diffs, worktreeID)
	delete(p.proj.worktreeFiles, worktreeID)
	p.proj.bumpWorktreeFilesRev()
	p.proj.bumpWorktreeSessionsRev(worktreeID)
	p.mu.Unlock()
	p.notifySubscribers()
	p.syncBranchesBestEffort(ctx, hostID, projectID)
	return nil
}

// ListSessions lists sessions on hostID (optionally scoped to projectID).
func (p *Pool) ListSessions(ctx context.Context, hostID, projectID string, includeArchived bool) ([]protocol.Session, error) {
	conn, err := p.activeConn(hostID)
	if err != nil {
		return nil, err
	}
	var raw json.RawMessage
	if err := conn.Call(ctx, protocol.MethodSessionList, map[string]any{
		"project_id":       projectID,
		"include_archived": includeArchived,
	}, &raw); err != nil {
		return nil, err
	}
	list, err := decodeSliceOrWrapped[protocol.Session](raw, "sessions")
	if err != nil {
		return nil, err
	}

	trimmedHostID := strings.TrimSpace(hostID)
	trimmedProjectID := strings.TrimSpace(projectID)
	var returnedIDs map[string]struct{}
	if !includeArchived {
		returnedIDs = make(map[string]struct{}, len(list))
	}

	p.mu.Lock()
	for i := range list {
		if trimmedHostID != "" {
			list[i].HostID = trimmedHostID
		}
		if list[i].Archived {
			// Keep StateSnapshot.Sessions strictly active-only so triage buckets,
			// Live Activities, and active sidebars never mix in archived threads.
			if !includeArchived {
				p.proj.evictSessionProjection(list[i].ID)
			} else {
				delete(p.proj.sessions, list[i].ID)
				if d, ok := p.proj.diffs[list[i].ID]; ok && (d.WorktreeID == "" || d.WorktreeID != list[i].ID) {
					delete(p.proj.diffs, list[i].ID)
				}
				delete(p.proj.sessionStatusSeq, list[i].ID)
				delete(p.proj.sessionLatestStatus, list[i].ID)
				delete(p.proj.sessionSyntheticPlaceholder, list[i].ID)
				p.proj.bumpSessionRev(list[i].ID)
			}
			continue
		}
		if !includeArchived && list[i].ID != "" {
			returnedIDs[list[i].ID] = struct{}{}
		}
		p.proj.upsertAuthoritativeSession(list[i], false)
	}
	if !includeArchived {
		for sid, sess := range p.proj.sessions {
			if strings.TrimSpace(sess.HostID) != trimmedHostID {
				continue
			}
			if trimmedProjectID != "" && strings.TrimSpace(sess.ProjectID) != trimmedProjectID {
				continue
			}
			if _, ok := returnedIDs[sid]; !ok {
				p.proj.evictSessionProjection(sid)
			}
		}
	}
	p.mu.Unlock()
	p.notifyHostHydrationAware(hostID)
	return list, nil
}

// CreateSession creates a new orchestrated agent session on hostID.
func (p *Pool) CreateSession(ctx context.Context, hostID string, params protocol.CreateSessionParams) (protocol.Session, error) {
	conn, err := p.activeConn(hostID)
	if err != nil {
		return protocol.Session{}, err
	}
	var raw json.RawMessage
	if err := conn.Call(ctx, protocol.MethodSessionCreate, params, &raw); err != nil {
		return protocol.Session{}, err
	}
	var sess protocol.Session
	if err := decodeSingleOrWrapped(raw, "session", &sess); err != nil {
		return protocol.Session{}, err
	}
	if trimmedHostID := strings.TrimSpace(hostID); trimmedHostID != "" {
		sess.HostID = trimmedHostID
	}
	if sess.ID != "" {
		p.mu.Lock()
		if sess.Archived {
			delete(p.proj.sessions, sess.ID)
			delete(p.proj.sessionStatusSeq, sess.ID)
			delete(p.proj.sessionLatestStatus, sess.ID)
			delete(p.proj.sessionSyntheticPlaceholder, sess.ID)
			p.proj.ensureTimeline(sess.ID)
			p.proj.recordArchivedTimelineAccess(sess.ID, hostID)
			p.proj.bumpSessionRev(sess.ID)
		} else {
			p.proj.sessionSawCreate[sess.ID] = true
			delete(p.proj.sessionMissingHistory, sess.ID)
			p.proj.upsertAuthoritativeSession(sess, true)
		}
		p.mu.Unlock()
		p.notifySubscribers()
	}
	return sess, nil
}

// GetSession retrieves a session record by sessionID on hostID.
func (p *Pool) GetSession(ctx context.Context, hostID, sessionID string) (protocol.Session, error) {
	conn, err := p.activeConn(hostID)
	if err != nil {
		return protocol.Session{}, err
	}
	var raw json.RawMessage
	if err := conn.Call(ctx, protocol.MethodSessionGet, map[string]any{
		"session_id": sessionID,
		"id":         sessionID,
	}, &raw); err != nil {
		return protocol.Session{}, err
	}
	var sess protocol.Session
	if err := decodeSingleOrWrapped(raw, "session", &sess); err != nil {
		return protocol.Session{}, err
	}
	if trimmedHostID := strings.TrimSpace(hostID); trimmedHostID != "" {
		sess.HostID = trimmedHostID
	}
	if sess.ID != "" {
		p.mu.Lock()
		if sess.Archived {
			delete(p.proj.sessions, sess.ID)
			delete(p.proj.sessionStatusSeq, sess.ID)
			delete(p.proj.sessionLatestStatus, sess.ID)
			delete(p.proj.sessionSyntheticPlaceholder, sess.ID)
			p.proj.ensureTimeline(sess.ID)
			p.proj.recordArchivedTimelineAccess(sess.ID, hostID)
			p.proj.bumpSessionRev(sess.ID)
		} else {
			p.proj.upsertAuthoritativeSession(sess, false)
		}
		p.mu.Unlock()
		p.notifyHostHydrationAware(hostID)
	}
	return sess, nil
}

// GetSessionDigest fetches a compact SessionDigest for sidebar/mobile views.
func (p *Pool) GetSessionDigest(ctx context.Context, hostID, sessionID string) (protocol.SessionDigest, error) {
	conn, err := p.activeConn(hostID)
	if err != nil {
		return protocol.SessionDigest{}, err
	}
	var raw json.RawMessage
	if err := conn.Call(ctx, protocol.MethodSessionDigest, map[string]any{
		"session_id": sessionID,
	}, &raw); err != nil {
		return protocol.SessionDigest{}, err
	}
	var digest protocol.SessionDigest
	if err := decodeSingleOrWrapped(raw, "digest", &digest); err != nil {
		return protocol.SessionDigest{}, err
	}
	p.mu.RLock()
	isGit := p.proj.sessionIsGitLocked(sessionID)
	p.mu.RUnlock()
	if !isGit {
		digest.Additions = 0
		digest.Deletions = 0
	}
	return digest, nil
}

// RenameSession updates a session's display title on hostID.
func (p *Pool) RenameSession(ctx context.Context, hostID, sessionID, title string) (protocol.Session, error) {
	conn, err := p.activeConn(hostID)
	if err != nil {
		return protocol.Session{}, err
	}
	var raw json.RawMessage
	if err := conn.Call(ctx, protocol.MethodSessionRename, map[string]any{
		"session_id": sessionID,
		"title":      title,
	}, &raw); err != nil {
		return protocol.Session{}, err
	}
	var sess protocol.Session
	_ = decodeSingleOrWrapped(raw, "session", &sess)

	p.mu.Lock()
	if sess.ID != "" {
		if trimmedHostID := strings.TrimSpace(hostID); trimmedHostID != "" {
			sess.HostID = trimmedHostID
		}
		p.proj.upsertAuthoritativeSession(sess, false)
	} else if existing, ok := p.proj.sessions[sessionID]; ok {
		existing.Title = title
		p.proj.sessions[sessionID] = existing
		p.proj.bumpSessionRev(sessionID)
		sess = cloneSession(existing)
	}
	p.mu.Unlock()
	p.notifySubscribers()
	return sess, nil
}

// ArchiveSession archives or unarchives sessionID on hostID.
func (p *Pool) ArchiveSession(ctx context.Context, hostID, sessionID string, archived bool) error {
	conn, err := p.activeConn(hostID)
	if err != nil {
		return err
	}
	if err := conn.Call(ctx, protocol.MethodSessionArchive, map[string]any{
		"session_id": sessionID,
		"archived":   archived,
	}, nil); err != nil {
		return err
	}
	if archived {
		p.mu.Lock()
		p.proj.evictSessionProjection(sessionID)
		p.mu.Unlock()
		p.notifySubscribers()
	} else {
		// Best-effort rehydrate the reactivated session back into the active projection
		// so both desktop and mobile sidebars display it immediately.
		if _, err := p.GetSession(ctx, hostID, sessionID); err != nil {
			// Fall back to refreshing active sessions if GetSession is unavailable on an older mock/host.
			_, _ = p.ListSessions(ctx, hostID, "", false)
		}
		p.triggerSessionTimelineBackfillAsync(hostID, sessionID)
	}
	return nil
}

// SleepSession hibernates sessionID's active harness subprocess on hostID while preserving history.
func (p *Pool) SleepSession(ctx context.Context, hostID, sessionID string) (protocol.Session, error) {
	conn, err := p.activeConn(hostID)
	if err != nil {
		return protocol.Session{}, err
	}
	var raw json.RawMessage
	if err := conn.Call(ctx, protocol.MethodSessionSleep, protocol.SessionSleepParams{
		SessionID: sessionID,
	}, &raw); err != nil {
		return protocol.Session{}, err
	}
	var sess protocol.Session
	if err := decodeSingleOrWrapped(raw, "session", &sess); err != nil {
		return protocol.Session{}, err
	}
	if sess.ID != "" {
		if trimmedHostID := strings.TrimSpace(hostID); trimmedHostID != "" {
			sess.HostID = trimmedHostID
		}
		p.mu.Lock()
		p.proj.upsertAuthoritativeSession(sess, true)
		delete(p.proj.approvals, sess.ID)
		delete(p.proj.approvalHosts, sess.ID)
		if tl, ok := p.proj.timelines[sess.ID]; ok {
			p.proj.clearTimelineStreamingForSession(sess.ID, tl)
		}
		p.mu.Unlock()
		p.notifySubscribers()
	}
	return sess, nil
}

// SetSessionState updates per-session unread, muted, and/or pinned preference flags on hostID.
func (p *Pool) SetSessionState(ctx context.Context, hostID string, params protocol.SetSessionStateParams) (protocol.Session, error) {
	conn, err := p.activeConn(hostID)
	if err != nil {
		return protocol.Session{}, err
	}
	var raw json.RawMessage
	if err := conn.Call(ctx, protocol.MethodSessionSetState, params, &raw); err != nil {
		return protocol.Session{}, err
	}
	var sess protocol.Session
	if err := decodeSingleOrWrapped(raw, "session", &sess); err != nil {
		return protocol.Session{}, err
	}
	if sess.ID != "" {
		if trimmedHostID := strings.TrimSpace(hostID); trimmedHostID != "" {
			sess.HostID = trimmedHostID
		}
		p.mu.Lock()
		p.proj.upsertAuthoritativeSession(sess, false)
		p.mu.Unlock()
		p.notifySubscribers()
	}
	return sess, nil
}

// DeleteSession permanently deletes sessionID on hostID and removes it from local projection.
func (p *Pool) DeleteSession(ctx context.Context, hostID, sessionID string) error {
	conn, err := p.activeConn(hostID)
	if err != nil {
		return err
	}
	if err := conn.Call(ctx, protocol.MethodSessionDelete, protocol.SessionDeleteParams{
		SessionID: sessionID,
	}, nil); err != nil {
		return err
	}
	p.mu.Lock()
	p.proj.evictSessionProjection(sessionID)
	p.mu.Unlock()
	p.notifySubscribers()
	return nil
}

// ListSessionCommands fetches available agent-native slash commands and workspace skills
// for sessionID on hostID, updates projected SessionCommands, and notifies subscribers.
func (p *Pool) ListSessionCommands(
	ctx context.Context,
	hostID, sessionID string,
) ([]protocol.SlashCommand, error) {
	conn, err := p.activeConn(hostID)
	if err != nil {
		return nil, err
	}
	trimmedSID := strings.TrimSpace(sessionID)
	var raw json.RawMessage
	if err := conn.Call(ctx, protocol.MethodSessionCommands, protocol.ListSessionCommandsParams{
		SessionID: trimmedSID,
	}, &raw); err != nil {
		return nil, err
	}
	list, err := decodeSliceOrWrapped[protocol.SlashCommand](raw, "commands")
	if err != nil {
		return nil, err
	}
	cloned := cloneSlashCommands(list)
	if trimmedSID != "" {
		p.mu.Lock()
		p.proj.SetSessionCommands(trimmedSID, cloned)
		p.mu.Unlock()
		p.notifySubscribers()
	}
	return cloneSlashCommands(cloned), nil
}

// RefreshHarnessModels triggers a live model catalog refresh on hostID for one harness
// (or all available discoverable harnesses when harness is empty), updates the host's
// projected Harnesses snapshot, and notifies subscribers.
func (p *Pool) RefreshHarnessModels(
	ctx context.Context,
	hostID string,
	harness protocol.HarnessKind,
	force bool,
) ([]protocol.HarnessInfo, error) {
	conn, err := p.activeConn(hostID)
	if err != nil {
		return nil, err
	}
	var raw json.RawMessage
	if err := conn.Call(ctx, protocol.MethodHarnessRefreshModels, protocol.RefreshHarnessModelsParams{
		Harness: harness,
		Force:   force,
	}, &raw); err != nil {
		return nil, err
	}
	list, err := decodeSliceOrWrapped[protocol.HarnessInfo](raw, "harnesses")
	if err != nil {
		return nil, err
	}
	cloned := cloneHarnesses(list)
	updated := false
	p.mu.Lock()
	if e, ok := p.hosts[hostID]; ok && e.conn == conn {
		e.state.Harnesses = cloneHarnesses(cloned)
		updated = true
	}
	p.mu.Unlock()
	if updated {
		p.notifySubscribers()
	}
	return cloned, nil
}

// ListRoles fetches resolved host model roles on hostID via `roles.list`,
// updates the host's projected Roles snapshot, and notifies subscribers.
func (p *Pool) ListRoles(
	ctx context.Context,
	hostID string,
	refresh bool,
) ([]protocol.ResolvedModelRole, error) {
	conn, err := p.activeConn(hostID)
	if err != nil {
		return nil, err
	}
	var raw json.RawMessage
	if err := conn.Call(ctx, protocol.MethodRolesList, protocol.RolesListParams{
		Refresh: refresh,
	}, &raw); err != nil {
		return nil, err
	}
	list, err := decodeSliceOrWrapped[protocol.ResolvedModelRole](raw, "roles")
	if err != nil {
		return nil, err
	}
	cloned := cloneResolvedModelRoles(list)
	if cloned == nil {
		cloned = []protocol.ResolvedModelRole{}
	}
	updated := false
	p.mu.Lock()
	if e, ok := p.hosts[hostID]; ok && e.conn == conn {
		e.state.Roles = cloneResolvedModelRoles(cloned)
		e.rolesUpdatedOnConn = true
		updated = true
	}
	p.mu.Unlock()
	if updated {
		p.notifyHostHydrationAware(hostID)
	}
	return cloned, nil
}

// SetRoles atomically replaces hostID's configured model role map via `roles.set`,
// updates the host's projected Roles snapshot, and notifies subscribers.
func (p *Pool) SetRoles(
	ctx context.Context,
	hostID string,
	roles map[string]protocol.ModelRoleConfig,
) ([]protocol.ResolvedModelRole, error) {
	conn, err := p.activeConn(hostID)
	if err != nil {
		return nil, err
	}
	if roles == nil {
		roles = map[string]protocol.ModelRoleConfig{}
	}
	var raw json.RawMessage
	if err := conn.Call(ctx, protocol.MethodRolesSet, protocol.RolesSetParams{
		Roles: roles,
	}, &raw); err != nil {
		return nil, err
	}
	list, err := decodeSliceOrWrapped[protocol.ResolvedModelRole](raw, "roles")
	if err != nil {
		return nil, err
	}
	cloned := cloneResolvedModelRoles(list)
	if cloned == nil {
		cloned = []protocol.ResolvedModelRole{}
	}
	updated := false
	p.mu.Lock()
	if e, ok := p.hosts[hostID]; ok && e.conn == conn {
		e.state.Roles = cloneResolvedModelRoles(cloned)
		e.rolesUpdatedOnConn = true
		updated = true
	}
	p.mu.Unlock()
	if updated {
		p.notifySubscribers()
	}
	return cloned, nil
}

// SetSessionHarness switches a session's active harness in-place with portable context handoff.
func (p *Pool) SetSessionHarness(ctx context.Context, hostID, sessionID string, harness protocol.HarnessKind, model string) (protocol.Session, error) {
	return p.SetSessionHarnessWithEffort(ctx, hostID, sessionID, harness, model, "")
}

// SetSessionHarnessWithEffort switches a session's active harness in-place with portable context
// handoff and optional model and reasoning effort overrides.
func (p *Pool) SetSessionHarnessWithEffort(
	ctx context.Context,
	hostID, sessionID string,
	harness protocol.HarnessKind,
	model, effort string,
) (protocol.Session, error) {
	conn, err := p.activeConn(hostID)
	if err != nil {
		return protocol.Session{}, err
	}
	trimmedEffort := strings.TrimSpace(effort)
	var raw json.RawMessage
	if err := conn.Call(ctx, protocol.MethodSessionSetHarness, protocol.SetSessionHarnessParams{
		SessionID:       sessionID,
		Harness:         harness,
		Model:           model,
		ReasoningEffort: trimmedEffort,
	}, &raw); err != nil {
		return protocol.Session{}, err
	}
	var sess protocol.Session
	if err := decodeSingleOrWrapped(raw, "session", &sess); err != nil {
		return protocol.Session{}, err
	}
	if trimmedHostID := strings.TrimSpace(hostID); trimmedHostID != "" {
		sess.HostID = trimmedHostID
	}
	updated := false
	p.mu.Lock()
	if sess.ID != "" {
		p.proj.upsertAuthoritativeSession(sess, false)
		updated = true
	} else if existing, ok := p.proj.sessions[sessionID]; ok {
		existing.Harness = harness
		if model != "" {
			existing.Model = model
		}
		if trimmedEffort != "" {
			existing.ReasoningEffort = trimmedEffort
		}
		p.proj.sessions[sessionID] = cloneSession(existing)
		p.proj.bumpSessionRev(sessionID)
		sess = cloneSession(existing)
		updated = true
	}
	p.mu.Unlock()
	if updated {
		p.notifySubscribers()
	}
	return sess, nil
}

// MoveSessionWorktree moves an idle session to an existing or newly created worktree.
func (p *Pool) MoveSessionWorktree(ctx context.Context, hostID string, params protocol.MoveSessionWorktreeParams) (protocol.Session, error) {
	conn, err := p.activeConn(hostID)
	if err != nil {
		return protocol.Session{}, err
	}
	var raw json.RawMessage
	if err := conn.Call(ctx, protocol.MethodSessionMoveWorktree, params, &raw); err != nil {
		return protocol.Session{}, err
	}
	var sess protocol.Session
	if err := decodeSingleOrWrapped(raw, "session", &sess); err != nil {
		return protocol.Session{}, err
	}
	if trimmedHostID := strings.TrimSpace(hostID); trimmedHostID != "" {
		sess.HostID = trimmedHostID
	}
	updated := false
	p.mu.Lock()
	if sess.ID != "" {
		p.proj.upsertAuthoritativeSession(sess, false)
		updated = true
	} else if existing, ok := p.proj.sessions[params.SessionID]; ok && params.WorktreeID != "" {
		existing.WorktreeID = params.WorktreeID
		p.proj.sessions[params.SessionID] = cloneSession(existing)
		p.proj.bumpSessionRev(params.SessionID)
		sess = cloneSession(existing)
		updated = true
	}
	p.mu.Unlock()
	if updated {
		p.notifySubscribers()
	}
	return sess, nil
}

// PreviewSessionHandoff requests a budgeted portable context handoff preview for a session.
func (p *Pool) PreviewSessionHandoff(ctx context.Context, hostID string, params protocol.HandoffPreviewParams) (protocol.ContextHandoffPacket, error) {
	conn, err := p.activeConn(hostID)
	if err != nil {
		return protocol.ContextHandoffPacket{}, err
	}
	var raw json.RawMessage
	if err := conn.Call(ctx, protocol.MethodSessionHandoffPreview, params, &raw); err != nil {
		return protocol.ContextHandoffPacket{}, err
	}
	var pkt protocol.ContextHandoffPacket
	if err := decodeSingleOrWrapped(raw, "handoff", &pkt); err != nil {
		return protocol.ContextHandoffPacket{}, err
	}
	return pkt, nil
}

// ListMemories lists backend-persisted structured memories for a project/session on hostID.
func (p *Pool) ListMemories(ctx context.Context, hostID, projectID, sessionID, scope string) ([]protocol.MemoryRecord, error) {
	conn, err := p.activeConn(hostID)
	if err != nil {
		return nil, err
	}
	var raw json.RawMessage
	if err := conn.Call(ctx, protocol.MethodMemoryList, protocol.MemoryListParams{
		ProjectID: projectID,
		SessionID: sessionID,
		Scope:     scope,
	}, &raw); err != nil {
		return nil, err
	}
	return decodeSliceOrWrapped[protocol.MemoryRecord](raw, "memories")
}

// UpsertMemory creates or updates a user/agent structured memory entry on hostID.
func (p *Pool) UpsertMemory(ctx context.Context, hostID string, params protocol.MemoryUpsertParams) error {
	conn, err := p.activeConn(hostID)
	if err != nil {
		return err
	}
	return conn.Call(ctx, protocol.MethodMemoryUpsert, params, nil)
}

// ListPeers fetches live sibling session presences, detected file overlaps, active claims,
// and effective peer policy for a project on hostID, synchronizing projected Peer* state.
func (p *Pool) ListPeers(ctx context.Context, hostID string, params protocol.PeerListParams) (protocol.PeerListResult, error) {
	conn, err := p.activeConn(hostID)
	if err != nil {
		return protocol.PeerListResult{}, err
	}
	var res protocol.PeerListResult
	if err := conn.Call(ctx, protocol.MethodPeerList, params, &res); err != nil {
		return protocol.PeerListResult{}, err
	}

	projID := strings.TrimSpace(res.ProjectID)
	if projID == "" {
		projID = strings.TrimSpace(params.ProjectID)
	}
	res.ProjectID = projID
	if res.Peers == nil {
		res.Peers = []protocol.PeerPresence{}
	}

	p.mu.Lock()
	if projID != "" && strings.TrimSpace(hostID) != "" {
		p.proj.projectHosts[projID] = strings.TrimSpace(hostID)
	}
	p.proj.setPeerPresences(projID, res.Peers)
	if projID != "" {
		p.proj.setPeerOverlaps(projID, res.Overlaps)
	}
	if res.Policy.Policy != "" {
		p.proj.setListedPeerPolicy(hostID, projID, res.Policy)
	}
	p.mu.Unlock()
	p.notifyHostHydrationAware(hostID)

	return clonePeerListResult(res), nil
}

// ListPeerMessages fetches persisted peer mailbox messages on hostID and projects them
// into the corresponding SessionTimeline.PeerMessages slices deduplicated by message ID.
func (p *Pool) ListPeerMessages(ctx context.Context, hostID string, params protocol.PeerMessagesParams) (protocol.PeerMessagesResult, error) {
	conn, err := p.activeConn(hostID)
	if err != nil {
		return protocol.PeerMessagesResult{}, err
	}
	var res protocol.PeerMessagesResult
	if err := conn.Call(ctx, protocol.MethodPeerMessages, params, &res); err != nil {
		return protocol.PeerMessagesResult{}, err
	}
	if res.Messages == nil {
		res.Messages = []protocol.PeerMessage{}
	}

	if len(res.Messages) > 0 {
		p.mu.Lock()
		p.proj.projectPeerMessagesBatch(params.SessionID, res.Messages)
		p.mu.Unlock()
		p.notifyHostHydrationAware(hostID)
	}
	return clonePeerMessagesResult(res), nil
}

// GetPeerPolicy fetches the effective peer collaboration policy for projectID (or host default
// when projectID is empty) on hostID and updates projected PeerPolicies.
func (p *Pool) GetPeerPolicy(ctx context.Context, hostID, projectID string) (protocol.PeerPolicy, error) {
	conn, err := p.activeConn(hostID)
	if err != nil {
		return protocol.PeerPolicy{}, err
	}
	trimmedProj := strings.TrimSpace(projectID)
	var raw json.RawMessage
	if err := conn.Call(ctx, protocol.MethodPeerPolicyGet, protocol.PeerPolicyGetParams{
		ProjectID: trimmedProj,
	}, &raw); err != nil {
		return protocol.PeerPolicy{}, err
	}
	pol, resProjID, inherited, err := decodePeerPolicyResponse(raw)
	if err != nil {
		return protocol.PeerPolicy{}, err
	}
	keyProjID := trimmedProj
	if keyProjID == "" {
		keyProjID = strings.TrimSpace(resProjID)
	}

	p.mu.Lock()
	p.proj.setQueriedPeerPolicy(hostID, keyProjID, pol, inherited)
	p.mu.Unlock()
	p.notifyHostHydrationAware(hostID)
	return pol, nil
}

// SetPeerPolicy updates host-level (empty params.ProjectID) or project-level peer collaboration
// policy on hostID and updates projected PeerPolicies.
func (p *Pool) SetPeerPolicy(ctx context.Context, hostID string, params protocol.PeerPolicySetParams) (protocol.PeerPolicy, error) {
	conn, err := p.activeConn(hostID)
	if err != nil {
		return protocol.PeerPolicy{}, err
	}
	var raw json.RawMessage
	if err := conn.Call(ctx, protocol.MethodPeerPolicySet, params, &raw); err != nil {
		return protocol.PeerPolicy{}, err
	}
	pol, resProjID, _, err := decodePeerPolicyResponse(raw)
	if err != nil {
		return protocol.PeerPolicy{}, err
	}
	keyProjID := strings.TrimSpace(params.ProjectID)
	if keyProjID == "" {
		keyProjID = strings.TrimSpace(resProjID)
	}

	p.mu.Lock()
	p.proj.setPeerPolicy(hostID, keyProjID, pol)
	p.mu.Unlock()
	p.notifySubscribers()
	return pol, nil
}

// RefreshHostPeers opportunistically hydrates host-level peer policy and per-project
// peer presences, overlaps, and policies for all projected projects on hostID.
// Older daemons that do not implement peer.* RPC methods degrade gracefully.
func (p *Pool) RefreshHostPeers(ctx context.Context, hostID string) {
	if strings.TrimSpace(hostID) == "" {
		return
	}
	p.syncHostPeerPolicyBestEffort(ctx, hostID)

	p.mu.RLock()
	var projectIDs []string
	for pid := range p.proj.projects {
		if p.proj.projectBelongsToHost(pid, hostID) && strings.TrimSpace(pid) != "" {
			projectIDs = append(projectIDs, pid)
		}
	}
	p.mu.RUnlock()
	sort.Strings(projectIDs)

	for _, pid := range projectIDs {
		p.syncProjectPeersBestEffort(ctx, hostID, pid)
	}
}

func (p *Pool) syncHostPeerPolicyBestEffort(ctx context.Context, hostID string) {
	if strings.TrimSpace(hostID) == "" {
		return
	}
	if _, err := p.GetPeerPolicy(ctx, hostID, ""); err != nil {
		// Opportunistic sync: ignore MethodNotFound / unsupported / transient errors cleanly.
		_ = err
	}
}

func (p *Pool) syncProjectPeersBestEffort(ctx context.Context, hostID, projectID string) {
	pid := strings.TrimSpace(projectID)
	if strings.TrimSpace(hostID) == "" || pid == "" {
		return
	}
	if _, err := p.ListPeers(ctx, hostID, protocol.PeerListParams{
		ProjectID:   pid,
		IncludeSelf: true,
	}); err != nil {
		// Opportunistic sync: ignore MethodNotFound / unsupported / transient errors cleanly.
		_ = err
	}
}

func decodePeerPolicyResponse(raw json.RawMessage) (policy protocol.PeerPolicy, projectID string, inherited bool, err error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return protocol.PeerPolicy{}, "", false, nil
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &obj); err == nil {
		if inner, ok := obj["policy"]; ok {
			innerTrim := bytes.TrimSpace(inner)
			if len(innerTrim) > 0 && innerTrim[0] == '{' {
				var wrapped protocol.PeerPolicyGetResult
				if err := json.Unmarshal(trimmed, &wrapped); err != nil {
					return protocol.PeerPolicy{}, "", false, err
				}
				return wrapped.Policy, wrapped.ProjectID, wrapped.Inherited, nil
			}
		}
	}
	var bare protocol.PeerPolicy
	if err := json.Unmarshal(trimmed, &bare); err != nil {
		return protocol.PeerPolicy{}, "", false, err
	}
	return bare, "", false, nil
}

func clonePeerListResult(res protocol.PeerListResult) protocol.PeerListResult {
	cp := res
	if res.Peers == nil {
		cp.Peers = []protocol.PeerPresence{}
	} else {
		cp.Peers = make([]protocol.PeerPresence, len(res.Peers))
		for i, peer := range res.Peers {
			cp.Peers[i] = clonePeerPresence(peer)
		}
	}
	if len(res.Overlaps) > 0 {
		cp.Overlaps = cloneFileOverlaps(res.Overlaps)
	}
	if len(res.Claims) > 0 {
		cp.Claims = slices.Clone(res.Claims)
	}
	return cp
}

func clonePeerMessagesResult(res protocol.PeerMessagesResult) protocol.PeerMessagesResult {
	cp := res
	if res.Messages == nil {
		cp.Messages = []protocol.PeerMessage{}
	} else {
		cp.Messages = make([]protocol.PeerMessage, len(res.Messages))
		for i, msg := range res.Messages {
			cp.Messages[i] = clonePeerMessage(msg)
		}
	}
	return cp
}

// SetSessionModel switches the active model for sessionID on hostID.
func (p *Pool) SetSessionModel(ctx context.Context, hostID, sessionID, model string) error {
	return p.SetSessionModelWithEffort(ctx, hostID, sessionID, model, "")
}

// SetSessionModelWithEffort updates the active model and/or reasoning effort for sessionID on hostID.
func (p *Pool) SetSessionModelWithEffort(ctx context.Context, hostID, sessionID, model, effort string) error {
	conn, err := p.activeConn(hostID)
	if err != nil {
		return err
	}
	trimmedModel := strings.TrimSpace(model)
	trimmedEffort := strings.TrimSpace(effort)
	params := map[string]any{
		"session_id": sessionID,
	}
	if trimmedModel != "" {
		params["model"] = trimmedModel
	}
	if trimmedEffort != "" {
		params["reasoning_effort"] = trimmedEffort
	}
	var raw json.RawMessage
	if err := conn.Call(ctx, protocol.MethodSessionSetModel, params, &raw); err != nil {
		return err
	}
	var sess protocol.Session
	_ = decodeSingleOrWrapped(raw, "session", &sess)

	p.mu.Lock()
	if sess.ID != "" {
		if trimmedHostID := strings.TrimSpace(hostID); trimmedHostID != "" {
			sess.HostID = trimmedHostID
		}
		p.proj.upsertAuthoritativeSession(sess, false)
	} else if s, ok := p.proj.sessions[sessionID]; ok {
		if trimmedModel != "" {
			s.Model = trimmedModel
		}
		if trimmedEffort != "" {
			s.ReasoningEffort = trimmedEffort
		}
		p.proj.sessions[sessionID] = cloneSession(s)
		p.proj.bumpSessionRev(sessionID)
	}
	p.mu.Unlock()
	p.notifySubscribers()
	return nil
}

// SetSessionAccessMode updates the autonomy AccessMode for sessionID on hostID.
func (p *Pool) SetSessionAccessMode(ctx context.Context, hostID, sessionID string, mode protocol.AccessMode) error {
	conn, err := p.activeConn(hostID)
	if err != nil {
		return err
	}
	if err := conn.Call(ctx, protocol.MethodSessionSetAccessMode, map[string]any{
		"session_id":  sessionID,
		"access_mode": mode,
	}, nil); err != nil {
		return err
	}
	p.mu.Lock()
	if s, ok := p.proj.sessions[sessionID]; ok {
		s.AccessMode = mode
		p.proj.sessions[sessionID] = s
		p.proj.bumpSessionRev(sessionID)
	}
	p.mu.Unlock()
	p.notifySubscribers()
	return nil
}

// StartTurn inserts an OptimisticMessage immediately into projected timeline state,
// sends `turn.start` with `client_msg_id`, and returns the effective `clientMsgID`.
func (p *Pool) StartTurn(
	ctx context.Context,
	hostID string,
	params protocol.StartTurnParams,
	clientMsgID string,
) (string, error) {
	if strings.TrimSpace(params.SessionID) == "" {
		return "", protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "session_id must not be empty", nil)
	}
	msgID := strings.TrimSpace(clientMsgID)
	if msgID == "" {
		msgID = generateClientMsgID()
	}

	paramsCopy := params
	paramsCopy.Attachments = slices.Clone(params.Attachments)
	p.mu.Lock()
	e, ok := p.hosts[hostID]
	if !ok {
		p.mu.Unlock()
		return "", protocol.NewRPCError(protocol.CodeNotFound, protocol.ErrInvalidParams, "unknown host", map[string]any{"host_id": hostID})
	}
	conn := e.conn
	epoch := e.liveEpoch
	_, hadSess := p.proj.sessions[params.SessionID]
	p.proj.putOptimistic(&optimisticRecord{
		hostID:    hostID,
		liveEpoch: epoch,
		msg: OptimisticMessage{
			ClientMsgID:    msgID,
			SessionID:      params.SessionID,
			Kind:           OptimisticKindTurnStart,
			Text:           params.Prompt,
			Attachments:    slices.Clone(params.Attachments),
			CreatedAt:      time.Now().UTC(),
			DeliveryFailed: false,
		},
		startParams: &paramsCopy,
	})
	p.mu.Unlock()
	p.notifySubscribers()

	if conn == nil {
		p.mu.Lock()
		changed := p.proj.setOptimisticFailed(msgID, true)
		p.mu.Unlock()
		if changed {
			p.notifySubscribers()
		}
		return msgID, protocol.NewRPCError(protocol.CodeRelayError, protocol.ErrRelayUnreachable, "host is disconnected", map[string]any{"host_id": hostID})
	}

	err := conn.Call(ctx, protocol.MethodTurnStart, wireStartTurnParams{
		StartTurnParams: params,
		ClientMsgID:     msgID,
	}, nil)
	if err != nil {
		p.mu.Lock()
		changed := p.proj.setOptimisticFailed(msgID, true)
		p.mu.Unlock()
		if changed {
			p.notifySubscribers()
		}
		return msgID, err
	}
	if !hadSess {
		p.ensureSessionActiveAfterSend(ctx, hostID, params.SessionID)
	}
	return msgID, nil
}

// SteerTurn inserts an OptimisticMessage immediately into projected timeline state,
// sends `turn.steer` with `client_msg_id`, and returns the effective `clientMsgID`.
func (p *Pool) SteerTurn(
	ctx context.Context,
	hostID string,
	params protocol.SteerTurnParams,
	clientMsgID string,
) (string, error) {
	if strings.TrimSpace(params.SessionID) == "" {
		return "", protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "session_id must not be empty", nil)
	}
	msgID := strings.TrimSpace(clientMsgID)
	if msgID == "" {
		msgID = generateClientMsgID()
	}

	paramsCopy := params
	paramsCopy.Annotations = slices.Clone(params.Annotations)
	p.mu.Lock()
	e, ok := p.hosts[hostID]
	if !ok {
		p.mu.Unlock()
		return "", protocol.NewRPCError(protocol.CodeNotFound, protocol.ErrInvalidParams, "unknown host", map[string]any{"host_id": hostID})
	}
	conn := e.conn
	epoch := e.liveEpoch
	_, hadSess := p.proj.sessions[params.SessionID]
	p.proj.putOptimistic(&optimisticRecord{
		hostID:    hostID,
		liveEpoch: epoch,
		msg: OptimisticMessage{
			ClientMsgID:    msgID,
			SessionID:      params.SessionID,
			Kind:           OptimisticKindTurnSteer,
			Text:           params.Instruction,
			Annotations:    slices.Clone(params.Annotations),
			CreatedAt:      time.Now().UTC(),
			DeliveryFailed: false,
		},
		steerParams: &paramsCopy,
	})
	p.mu.Unlock()
	p.notifySubscribers()

	if conn == nil {
		p.mu.Lock()
		changed := p.proj.setOptimisticFailed(msgID, true)
		p.mu.Unlock()
		if changed {
			p.notifySubscribers()
		}
		return msgID, protocol.NewRPCError(protocol.CodeRelayError, protocol.ErrRelayUnreachable, "host is disconnected", map[string]any{"host_id": hostID})
	}

	err := conn.Call(ctx, protocol.MethodTurnSteer, wireSteerTurnParams{
		SteerTurnParams: params,
		ClientMsgID:     msgID,
	}, nil)
	if err != nil {
		p.mu.Lock()
		changed := p.proj.setOptimisticFailed(msgID, true)
		p.mu.Unlock()
		if changed {
			p.notifySubscribers()
		}
		return msgID, err
	}
	if !hadSess {
		p.ensureSessionActiveAfterSend(ctx, hostID, params.SessionID)
	}
	return msgID, nil
}

// SendMessage atomically delivers a user prompt via `turn.send` with optimistic tracking and
// automatic reconciliation across started/steered/queued/interrupt_queued outcomes.
// When connected to an older daemon without `turn.send`, it transparently falls back to
// legacy `turn.start` / `turn.steer` / `turn.queue` with conflict recovery.
func (p *Pool) SendMessage(
	ctx context.Context,
	hostID string,
	params protocol.SendTurnParams,
	clientMsgID string,
) (protocol.SendTurnResult, error) {
	sessionID := strings.TrimSpace(params.SessionID)
	if sessionID == "" {
		return protocol.SendTurnResult{}, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "session_id must not be empty", nil)
	}
	msgID := strings.TrimSpace(clientMsgID)
	if msgID == "" {
		msgID = strings.TrimSpace(params.ClientMsgID)
	}
	if msgID == "" {
		msgID = generateClientMsgID()
	}

	paramsCopy := params
	paramsCopy.SessionID = sessionID
	paramsCopy.ClientMsgID = msgID
	paramsCopy.Attachments = slices.Clone(params.Attachments)
	paramsCopy.Annotations = slices.Clone(params.Annotations)
	if paramsCopy.Delivery == "" {
		paramsCopy.Delivery = protocol.SendDeliveryAuto
	}

	p.mu.Lock()
	e, ok := p.hosts[hostID]
	if !ok {
		p.mu.Unlock()
		return protocol.SendTurnResult{}, protocol.NewRPCError(protocol.CodeNotFound, protocol.ErrInvalidParams, "unknown host", map[string]any{"host_id": hostID})
	}
	conn := e.conn
	epoch := e.liveEpoch
	sess, hasSess := p.proj.sessions[sessionID]
	tl := p.proj.timelines[sessionID]
	isRunning := isSessionActiveForSend(sess, hasSess, tl)
	optKind := OptimisticKindTurnStart
	if isRunning && hasSess && sess.Capabilities.CanSteer &&
		(paramsCopy.Delivery == protocol.SendDeliveryAuto || paramsCopy.Delivery == protocol.SendDeliverySteer) {
		optKind = OptimisticKindTurnSteer
	}
	p.proj.putOptimistic(&optimisticRecord{
		hostID:    hostID,
		liveEpoch: epoch,
		msg: OptimisticMessage{
			ClientMsgID:    msgID,
			SessionID:      sessionID,
			Kind:           optKind,
			Text:           paramsCopy.Prompt,
			Attachments:    slices.Clone(paramsCopy.Attachments),
			Annotations:    slices.Clone(paramsCopy.Annotations),
			CreatedAt:      time.Now().UTC(),
			DeliveryFailed: false,
		},
		sendParams: &paramsCopy,
	})
	p.mu.Unlock()
	p.notifySubscribers()

	if conn == nil {
		p.mu.Lock()
		changed := p.proj.setOptimisticFailed(msgID, true)
		p.mu.Unlock()
		if changed {
			p.notifySubscribers()
		}
		return protocol.SendTurnResult{SessionID: sessionID, ClientMsgID: msgID}, protocol.NewRPCError(protocol.CodeRelayError, protocol.ErrRelayUnreachable, "host is disconnected", map[string]any{"host_id": hostID})
	}

	var res protocol.SendTurnResult
	err := conn.Call(ctx, protocol.MethodTurnSend, paramsCopy, &res)
	if err != nil {
		var rpcErr *protocol.RPCError
		if errors.As(err, &rpcErr) && rpcErr.Code == protocol.CodeMethodNotFound {
			legacyRes, legacyErr := p.sendMessageLegacyFallback(ctx, conn, hostID, paramsCopy, msgID)
			if legacyErr == nil && !hasSess {
				p.ensureSessionActiveAfterSend(ctx, hostID, sessionID)
			}
			return legacyRes, legacyErr
		}
		p.mu.Lock()
		changed := p.proj.setOptimisticFailed(msgID, true)
		p.mu.Unlock()
		if changed {
			p.notifySubscribers()
		}
		return protocol.SendTurnResult{SessionID: sessionID, ClientMsgID: msgID}, err
	}
	if strings.TrimSpace(res.Action) == "" {
		legacyRes, legacyErr := p.sendMessageLegacyFallback(ctx, conn, hostID, paramsCopy, msgID)
		if legacyErr == nil && !hasSess {
			p.ensureSessionActiveAfterSend(ctx, hostID, sessionID)
		}
		return legacyRes, legacyErr
	}

	if res.ClientMsgID == "" {
		res.ClientMsgID = msgID
	}
	if res.SessionID == "" {
		res.SessionID = sessionID
	}
	if res.Action == "queued" || res.Action == "interrupt_queued" {
		p.mu.Lock()
		removed := p.proj.removeOptimistic(sessionID, msgID)
		p.mu.Unlock()
		if removed {
			p.notifySubscribers()
		}
	}
	if !hasSess {
		p.ensureSessionActiveAfterSend(ctx, hostID, sessionID)
	}
	return res, nil
}

func (p *Pool) triggerSessionTimelineBackfillAsync(hostID, sessionID string) {
	if p == nil {
		return
	}
	trimmedHostID := strings.TrimSpace(hostID)
	trimmedSID := strings.TrimSpace(sessionID)
	if trimmedHostID == "" || trimmedSID == "" {
		return
	}
	p.mu.Lock()
	if p.closed.Load() || p.bgCtx.Err() != nil {
		p.mu.Unlock()
		return
	}
	e, ok := p.hosts[trimmedHostID]
	if !ok || e.conn == nil || p.proj == nil || p.proj.sessionBackfilled[trimmedSID] {
		p.mu.Unlock()
		return
	}
	p.backfillWG.Add(1)
	p.mu.Unlock()

	go func() {
		defer p.backfillWG.Done()
		defer recoverBackgroundPanic("triggerSessionTimelineBackfillAsync")
		hydrateCtx, cancel := context.WithTimeout(p.bgCtx, 45*time.Second)
		defer cancel()
		_ = p.HydrateSessionTimeline(hydrateCtx, trimmedHostID, trimmedSID)
	}()
}

// ensureSessionActiveAfterSend reconciles local projection when a message is sent to
// a session that was not yet in active StateSnapshot.Sessions (e.g. an archived session
// auto-reactivated by sending a message). If connected to an older daemon that did not
// auto-unarchive on send, it falls back to explicitly calling ArchiveSession(..., false).
func (p *Pool) ensureSessionActiveAfterSend(ctx context.Context, hostID, sessionID string) {
	sid := strings.TrimSpace(sessionID)
	if sid == "" {
		return
	}
	p.mu.RLock()
	_, isActive := p.proj.sessions[sid]
	p.mu.RUnlock()
	if !isActive {
		sess, err := p.GetSession(ctx, hostID, sid)
		if err != nil {
			var rpcErr *protocol.RPCError
			if errors.As(err, &rpcErr) && rpcErr.Code == protocol.CodeMethodNotFound {
				_, _ = p.ListSessions(ctx, hostID, "", false)
			}
			p.triggerSessionTimelineBackfillAsync(hostID, sid)
			return
		}
		if sess.Archived {
			if archiveErr := p.ArchiveSession(ctx, hostID, sid, false); archiveErr == nil {
				return
			}
		}
	}
	p.triggerSessionTimelineBackfillAsync(hostID, sid)
}

func isSessionActiveForSend(sess protocol.Session, hasSess bool, tl *SessionTimeline) bool {
	if hasSess && (sess.Status == protocol.SessionRunning || sess.Status == protocol.SessionWaitingApproval) {
		return true
	}
	if tl != nil && len(tl.Messages) > 0 && tl.Messages[len(tl.Messages)-1].Streaming {
		return true
	}
	return false
}

func (p *Pool) sendMessageLegacyFallback(
	ctx context.Context,
	conn *RPCConn,
	hostID string,
	params protocol.SendTurnParams,
	msgID string,
) (protocol.SendTurnResult, error) {
	sessionID := params.SessionID
	p.mu.RLock()
	sess, hasSess := p.proj.sessions[sessionID]
	tl := p.proj.timelines[sessionID]
	isRunning := isSessionActiveForSend(sess, hasSess, tl)
	canSteer := hasSess && sess.Capabilities.CanSteer
	p.mu.RUnlock()

	markFailed := func(err error) (protocol.SendTurnResult, error) {
		p.mu.Lock()
		changed := p.proj.setOptimisticFailed(msgID, true)
		p.mu.Unlock()
		if changed {
			p.notifySubscribers()
		}
		return protocol.SendTurnResult{SessionID: sessionID, ClientMsgID: msgID}, err
	}

	clearOptimistic := func() {
		p.mu.Lock()
		removed := p.proj.removeOptimistic(sessionID, msgID)
		p.mu.Unlock()
		if removed {
			p.notifySubscribers()
		}
	}

	doQueue := func() (protocol.SendTurnResult, error) {
		var qRes protocol.QueueTurnResult
		if err := conn.Call(ctx, protocol.MethodTurnQueue, protocol.QueueTurnParams{
			SessionID:   sessionID,
			Prompt:      params.Prompt,
			Attachments: params.Attachments,
		}, &qRes); err != nil {
			return markFailed(err)
		}
		clearOptimistic()
		action := "queued"
		if qRes.Position == 0 {
			action = "started"
		}
		return protocol.SendTurnResult{
			SessionID:   sessionID,
			Action:      action,
			QueueID:     qRes.QueueID,
			Position:    qRes.Position,
			ClientMsgID: msgID,
		}, nil
	}

	doStart := func() (protocol.SendTurnResult, error) {
		err := conn.Call(ctx, protocol.MethodTurnStart, wireStartTurnParams{
			StartTurnParams: protocol.StartTurnParams{
				SessionID:   sessionID,
				Prompt:      params.Prompt,
				Attachments: params.Attachments,
			},
			ClientMsgID: msgID,
		}, nil)
		if err == nil {
			return protocol.SendTurnResult{SessionID: sessionID, Action: "started", ClientMsgID: msgID}, nil
		}
		var rpcErr *protocol.RPCError
		if errors.As(err, &rpcErr) && (rpcErr.ErrorCode == protocol.ErrSessionBusy || rpcErr.Code == protocol.CodeConflict) {
			if canSteer && (params.Delivery == protocol.SendDeliveryAuto || params.Delivery == protocol.SendDeliverySteer) {
				if steerErr := conn.Call(ctx, protocol.MethodTurnSteer, wireSteerTurnParams{
					SteerTurnParams: protocol.SteerTurnParams{
						SessionID:   sessionID,
						Instruction: params.Prompt,
						Attachments: params.Attachments,
						Annotations: params.Annotations,
					},
					ClientMsgID: msgID,
				}, nil); steerErr == nil {
					return protocol.SendTurnResult{SessionID: sessionID, Action: "steered", ClientMsgID: msgID}, nil
				}
			}
			return doQueue()
		}
		return markFailed(err)
	}

	if params.Delivery == protocol.SendDeliveryQueue {
		return doQueue()
	}
	if !isRunning {
		return doStart()
	}
	if canSteer && (params.Delivery == protocol.SendDeliveryAuto || params.Delivery == protocol.SendDeliverySteer) {
		err := conn.Call(ctx, protocol.MethodTurnSteer, wireSteerTurnParams{
			SteerTurnParams: protocol.SteerTurnParams{
				SessionID:   sessionID,
				Instruction: params.Prompt,
				Attachments: params.Attachments,
				Annotations: params.Annotations,
			},
			ClientMsgID: msgID,
		}, nil)
		if err == nil {
			return protocol.SendTurnResult{SessionID: sessionID, Action: "steered", ClientMsgID: msgID}, nil
		}
		var rpcErr *protocol.RPCError
		if errors.As(err, &rpcErr) && (rpcErr.Code == protocol.CodeConflict || rpcErr.ErrorCode == protocol.ErrSessionBusy || rpcErr.ErrorCode == protocol.ErrCapabilityUnsupported) {
			return doStart()
		}
		return markFailed(err)
	}
	return doQueue()
}

// PromoteQueuedTurn atomically promotes a queued follow-up turn via `turn.promote`,
// falling back cleanly on older daemons.
func (p *Pool) PromoteQueuedTurn(
	ctx context.Context,
	hostID, sessionID, queueID string,
	interrupt bool,
) (protocol.SendTurnResult, error) {
	conn, err := p.activeConn(hostID)
	if err != nil {
		return protocol.SendTurnResult{}, err
	}
	sid := strings.TrimSpace(sessionID)
	p.mu.RLock()
	_, hadSess := p.proj.sessions[sid]
	p.mu.RUnlock()
	var res protocol.SendTurnResult
	err = conn.Call(ctx, protocol.MethodTurnPromote, protocol.PromoteQueuedTurnParams{
		SessionID: sessionID,
		QueueID:   queueID,
		Interrupt: interrupt,
	}, &res)
	if err == nil && strings.TrimSpace(res.Action) != "" {
		if !hadSess && sid != "" {
			p.ensureSessionActiveAfterSend(ctx, hostID, sid)
		}
		return res, nil
	}
	if err != nil {
		var rpcErr *protocol.RPCError
		if !errors.As(err, &rpcErr) || rpcErr.Code != protocol.CodeMethodNotFound {
			return protocol.SendTurnResult{}, err
		}
	}

	// Legacy fallback for older daemons without `turn.promote`.
	var queued *QueuedTurn
	p.mu.RLock()
	if tl, ok := p.proj.timelines[sessionID]; ok {
		for i := range tl.QueuedTurns {
			if tl.QueuedTurns[i].QueueID == queueID {
				cp := tl.QueuedTurns[i]
				queued = &cp
				break
			}
		}
	}
	p.mu.RUnlock()
	if queued == nil {
		return protocol.SendTurnResult{}, protocol.NewRPCError(protocol.CodeNotFound, protocol.ErrInvalidParams, "queued turn not found", nil)
	}
	if err := p.DequeueTurn(ctx, hostID, sessionID, queueID); err != nil {
		return protocol.SendTurnResult{}, err
	}
	delivery := protocol.SendDeliverySteer
	if interrupt {
		delivery = protocol.SendDeliveryInterrupt
	}
	return p.SendMessage(ctx, hostID, protocol.SendTurnParams{
		SessionID:   sessionID,
		Prompt:      queued.Prompt,
		Attachments: queued.Attachments,
		Delivery:    delivery,
	}, "")
}

// RetryOptimistic re-sends an unconfirmed or failed OptimisticMessage using its
// original `client_msg_id` (`[! 未送达 · 点击重发]` — P1-6).
func (p *Pool) RetryOptimistic(ctx context.Context, clientMsgID string) error {
	id := strings.TrimSpace(clientMsgID)
	p.mu.RLock()
	rec, ok := p.proj.optimistic[id]
	var hostID string
	var startCopy *protocol.StartTurnParams
	var steerCopy *protocol.SteerTurnParams
	var sendCopy *protocol.SendTurnParams
	if ok && rec != nil {
		hostID = rec.hostID
		if rec.startParams != nil {
			cp := *rec.startParams
			startCopy = &cp
		}
		if rec.steerParams != nil {
			cp := *rec.steerParams
			steerCopy = &cp
		}
		if rec.sendParams != nil {
			cp := *rec.sendParams
			sendCopy = &cp
		}
	}
	p.mu.RUnlock()

	if !ok {
		return protocol.NewRPCError(protocol.CodeNotFound, protocol.ErrInvalidParams, "optimistic message not found", map[string]any{"client_msg_id": id})
	}
	if sendCopy != nil {
		_, err := p.SendMessage(ctx, hostID, *sendCopy, id)
		return err
	}
	if startCopy != nil {
		_, err := p.StartTurn(ctx, hostID, *startCopy, id)
		return err
	}
	if steerCopy != nil {
		_, err := p.SteerTurn(ctx, hostID, *steerCopy, id)
		return err
	}
	return errors.New("client: optimistic record missing turn parameters")
}

// DismissOptimistic discards a failed or unconfirmed optimistic message from projected timeline state.
func (p *Pool) DismissOptimistic(clientMsgID string) bool {
	id := strings.TrimSpace(clientMsgID)
	if id == "" {
		return false
	}
	p.mu.Lock()
	removed := p.proj.removeOptimistic("", id)
	p.mu.Unlock()
	if removed {
		p.notifySubscribers()
	}
	return removed
}

// CancelTurn requests cancellation of an active turn on hostID.
func (p *Pool) CancelTurn(ctx context.Context, hostID, sessionID, turnID string) error {
	conn, err := p.activeConn(hostID)
	if err != nil {
		return err
	}
	return conn.Call(ctx, protocol.MethodTurnCancel, map[string]any{
		"session_id": sessionID,
		"turn_id":    turnID,
	}, nil)
}

// SubmitAnnotations sends inline Diff review notes back into sessionID on hostID.
func (p *Pool) SubmitAnnotations(ctx context.Context, hostID string, params protocol.SubmitAnnotationsParams) error {
	conn, err := p.activeConn(hostID)
	if err != nil {
		return err
	}
	sid := strings.TrimSpace(params.SessionID)
	p.mu.RLock()
	_, hadSess := p.proj.sessions[sid]
	p.mu.RUnlock()
	if err := conn.Call(ctx, protocol.MethodTurnSubmitAnnotations, params, nil); err != nil {
		return err
	}
	if !hadSess && sid != "" {
		p.ensureSessionActiveAfterSend(ctx, hostID, sid)
	}
	return nil
}

// QueueTurn enqueues a follow-up prompt into the session's FIFO queue on hostID.
func (p *Pool) QueueTurn(ctx context.Context, hostID string, params protocol.QueueTurnParams) (protocol.QueueTurnResult, error) {
	conn, err := p.activeConn(hostID)
	if err != nil {
		return protocol.QueueTurnResult{}, err
	}
	sid := strings.TrimSpace(params.SessionID)
	p.mu.RLock()
	_, hadSess := p.proj.sessions[sid]
	p.mu.RUnlock()
	var res protocol.QueueTurnResult
	if err := conn.Call(ctx, protocol.MethodTurnQueue, params, &res); err != nil {
		return protocol.QueueTurnResult{}, err
	}
	if !hadSess && sid != "" {
		p.ensureSessionActiveAfterSend(ctx, hostID, sid)
	}
	return res, nil
}

// DequeueTurn removes a queued follow-up prompt by queueID from sessionID on hostID.
func (p *Pool) DequeueTurn(ctx context.Context, hostID, sessionID, queueID string) error {
	conn, err := p.activeConn(hostID)
	if err != nil {
		return err
	}
	if err := conn.Call(ctx, protocol.MethodTurnDequeue, protocol.DequeueTurnParams{
		SessionID: sessionID,
		QueueID:   queueID,
	}, nil); err != nil {
		return err
	}
	p.mu.Lock()
	if tl, ok := p.proj.timelines[sessionID]; ok {
		if idx := slices.IndexFunc(tl.QueuedTurns, func(q QueuedTurn) bool {
			return q.QueueID == queueID
		}); idx >= 0 {
			tl.QueuedTurns = slices.Delete(tl.QueuedTurns, idx, idx+1)
			p.proj.bumpSessionRev(sessionID)
		}
	}
	p.mu.Unlock()
	p.notifySubscribers()
	return nil
}

// UpdatePlan persists human-edited plan steps on hostID and optionally notifies the session agent.
func (p *Pool) UpdatePlan(ctx context.Context, hostID string, params protocol.UpdatePlanParams) error {
	conn, err := p.activeConn(hostID)
	if err != nil {
		return err
	}
	var raw json.RawMessage
	if err := conn.Call(ctx, protocol.MethodPlanUpdate, params, &raw); err != nil {
		return err
	}
	steps := slices.Clone(params.Steps)
	var updated protocol.PlanUpdatedPayload
	if len(raw) > 0 && json.Unmarshal(raw, &updated) == nil && len(updated.Steps) > 0 {
		steps = slices.Clone(updated.Steps)
	}
	if strings.TrimSpace(params.SessionID) != "" {
		sid := strings.TrimSpace(params.SessionID)
		p.mu.Lock()
		_, hadSess := p.proj.sessions[sid]
		p.proj.plans[sid] = steps
		if curSeq := p.proj.sessionLastProjectedSeq[sid]; curSeq > p.proj.sessionPlanSeq[sid] {
			p.proj.sessionPlanSeq[sid] = curSeq
		}
		p.proj.bumpSessionRev(sid)
		p.mu.Unlock()
		p.notifySubscribers()
		if params.SendToAgent && !hadSess {
			p.ensureSessionActiveAfterSend(ctx, hostID, sid)
		}
	}
	return nil
}

// ListApprovals fetches pending ApprovalRequests on hostID (optionally filtered by sessionID)
// and synchronizes them into projected Approvals.
func (p *Pool) ListApprovals(ctx context.Context, hostID, sessionID string) ([]protocol.ApprovalRequest, error) {
	conn, err := p.activeConn(hostID)
	if err != nil {
		return nil, err
	}
	var raw json.RawMessage
	if err := conn.Call(ctx, protocol.MethodApprovalList, map[string]any{
		"session_id": sessionID,
	}, &raw); err != nil {
		return nil, err
	}
	list, err := decodeSliceOrWrapped[protocol.ApprovalRequest](raw, "approvals")
	if err != nil {
		return nil, err
	}

	p.mu.Lock()
	if sessionID != "" {
		p.proj.replaceApprovalsForSession(hostID, sessionID, list)
	} else {
		p.proj.replaceApprovalsForHost(hostID, list)
	}
	p.mu.Unlock()
	p.notifyHostHydrationAware(hostID)
	return list, nil
}

// RespondApproval resolves a pending ApprovalRequest on hostID, enforcing the P1-6
// sync gate so stale approvals cannot be clicked while PhaseSyncingSeq is active.
func (p *Pool) RespondApproval(ctx context.Context, hostID string, params protocol.RespondApprovalParams) error {
	if p.IsSyncing(hostID) {
		return protocol.NewRPCError(
			protocol.CodeConflict,
			protocol.ErrSessionBusy,
			"host is syncing missed events; approval response temporarily disabled",
			map[string]any{"host_id": hostID},
		)
	}
	conn, err := p.activeConn(hostID)
	if err != nil {
		return err
	}
	if err := conn.Call(ctx, protocol.MethodApprovalRespond, params, nil); err != nil {
		return err
	}
	p.mu.Lock()
	p.proj.removeApprovalByID(params.SessionID, params.ApprovalID)
	p.mu.Unlock()
	p.notifySubscribers()
	return nil
}

// RespondQuestion submits structured user answers (or cancellation) to a pending
// interactive question approval on hostID.
func (p *Pool) RespondQuestion(
	ctx context.Context,
	hostID, sessionID, approvalID string,
	answers []protocol.QuestionAnswer,
	cancelled bool,
) error {
	decision := protocol.DecisionAnswer
	if cancelled {
		decision = protocol.DecisionDeny
		answers = nil
	}
	return p.RespondApproval(ctx, hostID, protocol.RespondApprovalParams{
		ApprovalID: approvalID,
		SessionID:  sessionID,
		Decision:   decision,
		Answers:    answers,
	})
}

// CreatePairInvite requests a new 5-minute PairingBundle (`SKN-XXXX-XXXX` + QR payload) from hostID.
func (p *Pool) CreatePairInvite(ctx context.Context, hostID string) (protocol.PairingBundle, error) {
	conn, err := p.activeConn(hostID)
	if err != nil {
		return protocol.PairingBundle{}, err
	}
	var raw json.RawMessage
	if err := conn.Call(ctx, MethodAuthPairInvite, map[string]any{}, &raw); err != nil {
		return protocol.PairingBundle{}, err
	}
	var bundle protocol.PairingBundle
	if err := decodeSingleOrWrapped(raw, "bundle", &bundle); err != nil {
		return protocol.PairingBundle{}, err
	}
	return bundle, nil
}

// ListPairedClients lists issued remote device tokens on hostID.
func (p *Pool) ListPairedClients(ctx context.Context, hostID string) ([]pairmodel.PairedClient, error) {
	conn, err := p.activeConn(hostID)
	if err != nil {
		return nil, err
	}
	var raw json.RawMessage
	err = conn.Call(ctx, MethodAuthPairedList, map[string]any{}, &raw)
	for _, fallback := range []string{"auth.pair_list", "auth.paired_clients"} {
		if !isMethodNotFound(err) {
			break
		}
		err = conn.Call(ctx, fallback, map[string]any{}, &raw)
	}
	if err != nil {
		return nil, err
	}
	return decodeSliceOrWrapped[pairmodel.PairedClient](raw, "clients")
}

// RevokePairedClient revokes a paired device credential by ID on hostID.
func (p *Pool) RevokePairedClient(ctx context.Context, hostID, clientID string) error {
	conn, err := p.activeConn(hostID)
	if err != nil {
		return err
	}
	params := map[string]any{
		"id":        clientID,
		"client_id": clientID,
	}
	err = conn.Call(ctx, MethodAuthPairedRevoke, params, nil)
	for _, fallback := range []string{"auth.pair_revoke", "auth.revoke_client"} {
		if !isMethodNotFound(err) {
			break
		}
		err = conn.Call(ctx, fallback, params, nil)
	}
	return err
}

// RegisterPushDevice registers or updates a mobile device's remote push tokens
// and delivery preferences on hostID via MethodPushRegister (`push.register`).
func (p *Pool) RegisterPushDevice(ctx context.Context, hostID string, params protocol.RegisterPushDeviceParams) (protocol.PushDeviceRecord, error) {
	conn, err := p.activeConn(hostID)
	if err != nil {
		return protocol.PushDeviceRecord{}, err
	}
	var rec protocol.PushDeviceRecord
	if err := conn.Call(ctx, protocol.MethodPushRegister, params, &rec); err != nil {
		return protocol.PushDeviceRecord{}, err
	}
	return rec, nil
}

// UnregisterPushDevice removes a registered mobile push device on hostID via
// MethodPushUnregister (`push.unregister`).
func (p *Pool) UnregisterPushDevice(ctx context.Context, hostID, deviceID string) error {
	conn, err := p.activeConn(hostID)
	if err != nil {
		return err
	}
	return conn.Call(ctx, protocol.MethodPushUnregister, protocol.UnregisterPushDeviceParams{
		DeviceID: deviceID,
	}, nil)
}

// GetPushStatus queries hostID's relay push capability and sanitized registered
// push devices via MethodPushStatus (`push.status`).
func (p *Pool) GetPushStatus(ctx context.Context, hostID string) (protocol.PushStatusResult, error) {
	conn, err := p.activeConn(hostID)
	if err != nil {
		return protocol.PushStatusResult{}, err
	}
	var res protocol.PushStatusResult
	if err := conn.Call(ctx, protocol.MethodPushStatus, map[string]any{}, &res); err != nil {
		return protocol.PushStatusResult{}, err
	}
	return res, nil
}

// OpenPTY opens an escape-hatch PTY session on hostID and returns a *PTYConn
// implementing io.ReadWriteCloser + Resize(cols, rows uint16) error.
func (p *Pool) OpenPTY(ctx context.Context, hostID string, params protocol.PTYOpenParams) (*PTYConn, error) {
	p.mu.RLock()
	e, ok := p.hosts[hostID]
	var (
		conn       *RPCConn
		host       protocol.HostInfo
		activeMode protocol.TransportMode
		token      string
	)
	if ok {
		conn = e.conn
		host = e.state.Host
		activeMode = e.state.ActiveMode
		token = e.token
	}
	p.mu.RUnlock()

	if !ok {
		return nil, protocol.NewRPCError(protocol.CodeNotFound, protocol.ErrInvalidParams, "unknown host", map[string]any{"host_id": hostID})
	}
	if conn == nil {
		return nil, protocol.NewRPCError(protocol.CodeRelayError, protocol.ErrRelayUnreachable, "host is disconnected", map[string]any{"host_id": hostID})
	}

	var openRes protocol.PTYOpenResult
	if err := conn.Call(ctx, protocol.MethodPTYOpen, params, &openRes); err != nil {
		return nil, err
	}
	if strings.TrimSpace(openRes.PTYID) == "" {
		return nil, errors.New("client: pty.open returned empty pty_id")
	}

	var wsConn *websocket.Conn
	var cleanupTransport func()
	if strings.TrimSpace(openRes.WSPath) != "" &&
		(activeMode == protocol.TransportLocal || activeMode == protocol.TransportWSS) {
		dialed, cleanup, err := dialPTYWebSocket(ctx, host, activeMode, token, openRes.WSPath)
		if err != nil {
			closeCtx, closeCancel := context.WithTimeout(context.Background(), 3*time.Second)
			_ = conn.Call(closeCtx, protocol.MethodPTYClose, map[string]any{"pty_id": openRes.PTYID}, nil)
			closeCancel()
			return nil, err
		}
		wsConn = dialed
		cleanupTransport = cleanup
	}

	pty := newPTYConn(openRes.PTYID, conn, wsConn, cleanupTransport, func() {
		p.mu.Lock()
		if entry, exists := p.hosts[hostID]; exists {
			delete(entry.ptys, openRes.PTYID)
		}
		p.mu.Unlock()
	})

	p.mu.Lock()
	registered := false
	if entry, exists := p.hosts[hostID]; exists && entry.conn == conn {
		if entry.ptys == nil {
			entry.ptys = make(map[string]*PTYConn)
		}
		entry.ptys[openRes.PTYID] = pty
		registered = true
	}
	p.mu.Unlock()
	if !registered {
		_ = pty.Close()
		return nil, errors.New("client: pty opened but host ownership was lost before registration")
	}

	return pty, nil
}

func sortEventsBySeq(events []protocol.EventEnvelope) []protocol.EventEnvelope {
	if len(events) == 0 {
		return nil
	}
	if len(events) == 1 {
		return events
	}
	sorted := make([]protocol.EventEnvelope, len(events))
	copy(sorted, events)
	sort.SliceStable(sorted, func(i, j int) bool {
		return sorted[i].Seq < sorted[j].Seq
	})
	return sorted
}

func sleepWithContext(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func isMethodNotFound(err error) bool {
	var rpcErr *protocol.RPCError
	if !errors.As(err, &rpcErr) || rpcErr == nil {
		return false
	}
	return rpcErr.Code == protocol.CodeMethodNotFound || rpcErr.ErrorCode == protocol.ErrMethodNotFound
}

func generateClientMsgID() string {
	var b [12]byte
	if _, err := cryptorand.Read(b[:]); err != nil {
		return fmt.Sprintf("cmsg-%d", time.Now().UnixNano())
	}
	return "cmsg-" + hex.EncodeToString(b[:])
}
