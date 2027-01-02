package client

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/xinghe98/skein/pkg/protocol"
)

// ConnectionPhase describes fine-grained transport & event-catchup lifecycle phases
// surfaced to desktop ChatHeader pills and mobile native UIs (P1-4, P1-5, P1-6).
type ConnectionPhase string

const (
	PhaseDisconnected    ConnectionPhase = "disconnected"
	PhaseConnectingLocal ConnectionPhase = "connecting_local"
	PhaseConnectingSSH   ConnectionPhase = "connecting_ssh"
	PhaseConnectingWSS   ConnectionPhase = "connecting_wss"
	PhaseFallbackRelay   ConnectionPhase = "fallback_relay"
	PhaseSyncingSeq      ConnectionPhase = "syncing_seq"
	PhaseLive            ConnectionPhase = "live"
)

// Optimistic message kinds stored in SessionTimeline.Optimistic.
const (
	OptimisticKindTurnStart = "turn.start"
	OptimisticKindTurnSteer = "turn.steer"
)

// HostState represents the projected connection, sync cursor, error, and capability
// snapshot for a single registered skeind host.
type HostState struct {
	Host                protocol.HostInfo              `json:"host"`
	ActiveMode          protocol.TransportMode         `json:"active_mode"`
	Phase               ConnectionPhase                `json:"phase"`
	Hydrating           bool                           `json:"hydrating,omitempty"`
	SyncLocalSeq        uint64                         `json:"sync_local_seq"`
	SyncTargetSeq       uint64                         `json:"sync_target_seq"`
	ReconnectFailures   int                            `json:"reconnect_failures,omitempty"`
	AutoReconnectActive bool                           `json:"auto_reconnect_active,omitempty"`
	LastError           *protocol.RPCError             `json:"last_error,omitempty"`
	Harnesses           []protocol.HarnessInfo         `json:"harnesses,omitempty"`
	HarnessUpgrades     []protocol.HarnessUpgradeState `json:"harness_upgrades,omitempty"`
	Roles               []protocol.ResolvedModelRole   `json:"roles,omitempty"`
	HostedUpdates       []protocol.AppUpdateRelease    `json:"hosted_updates,omitempty"`
	UpdatesDir          string                         `json:"updates_dir,omitempty"`
	UpdatesURL          string                         `json:"updates_url,omitempty"`
	UsageQuotas         *protocol.UsageQuotasResult    `json:"usage_quotas,omitempty"`
}

// OptimisticMessage represents a locally submitted prompt or mid-turn steer bubble
// awaiting reconciliation against server-sequenced EventTurnStarted / EventTurnSteered
// carrying the matching `client_msg_id` (P1-6).
type OptimisticMessage struct {
	ClientMsgID    string                       `json:"client_msg_id"`
	SessionID      string                       `json:"session_id"`
	Kind           string                       `json:"kind"`
	Text           string                       `json:"text"`
	Attachments    []protocol.ContextAttachment `json:"attachments,omitempty"`
	Annotations    []protocol.InlineAnnotation  `json:"annotations,omitempty"`
	CreatedAt      time.Time                    `json:"created_at"`
	DeliveryFailed bool                         `json:"delivery_failed"`
}

// TimelineMessage represents an ordered user, assistant, or system message in a session.
type TimelineMessage struct {
	ID          string                       `json:"id"`
	Seq         uint64                       `json:"seq"`
	LastSeq     uint64                       `json:"last_seq,omitempty"`
	TurnID      string                       `json:"turn_id,omitempty"`
	Role        protocol.MessageRole         `json:"role"`
	Harness     protocol.HarnessKind         `json:"harness,omitempty"`
	Content     string                       `json:"content"`
	Attachments []protocol.ContextAttachment `json:"attachments,omitempty"`
	Annotations []protocol.InlineAnnotation  `json:"annotations,omitempty"`
	Steered     bool                         `json:"steered,omitempty"`
	Streaming   bool                         `json:"streaming,omitempty"`
	StopReason  string                       `json:"stop_reason,omitempty"`
	ClientMsgID string                       `json:"client_msg_id,omitempty"`
	Timestamp   time.Time                    `json:"timestamp"`
	UpdatedAt   time.Time                    `json:"updated_at,omitempty"`
}

// ThoughtBlock represents a collapsible reasoning block accumulated from EventThoughtDelta.
type ThoughtBlock struct {
	ThoughtID  string    `json:"thought_id"`
	Seq        uint64    `json:"seq"`
	LastSeq    uint64    `json:"last_seq,omitempty"`
	TurnID     string    `json:"turn_id,omitempty"`
	Content    string    `json:"content"`
	DurationMs int64     `json:"duration_ms,omitempty"`
	Completed  bool      `json:"completed"`
	Timestamp  time.Time `json:"timestamp"`
}

// ToolCallState tracks a tool execution across EventToolCallStarted and EventToolCallUpdated.
type ToolCallState struct {
	ToolCallID       string                  `json:"tool_call_id"`
	Seq              uint64                  `json:"seq"`
	LastSeq          uint64                  `json:"last_seq,omitempty"`
	TurnID           string                  `json:"turn_id,omitempty"`
	Name             string                  `json:"name"`
	Kind             string                  `json:"kind"`
	Input            json.RawMessage         `json:"input,omitempty"`
	Output           string                  `json:"output,omitempty"`
	Locations        []protocol.FileLocation `json:"locations,omitempty"`
	Additions        int                     `json:"additions,omitempty"`
	Deletions        int                     `json:"deletions,omitempty"`
	Status           string                  `json:"status"`
	ApprovalDecision string                  `json:"approval_decision,omitempty"`
	Timestamp        time.Time               `json:"timestamp"`
	UpdatedAt        time.Time               `json:"updated_at,omitempty"`
}

// TurnSummary records completion status, live streaming telemetry, and optional token usage for a turn.
type TurnSummary struct {
	TurnID                string               `json:"turn_id"`
	StopReason            string               `json:"stop_reason"`
	DurationMs            int64                `json:"duration_ms,omitempty"`
	Model                 string               `json:"model,omitempty"`
	CompletedSeq          uint64               `json:"completed_seq,omitempty"`
	Usage                 *protocol.TokenUsage `json:"usage,omitempty"`
	Completed             bool                 `json:"completed"`
	StartedAt             time.Time            `json:"started_at,omitempty"`
	CompletedAt           time.Time            `json:"completed_at,omitempty"`
	FirstTokenAt          time.Time            `json:"first_token_at,omitempty"`
	LastTokenAt           time.Time            `json:"last_token_at,omitempty"`
	LastActivityAt        time.Time            `json:"last_activity_at,omitempty"`
	ActiveStreamMs        int64                `json:"active_stream_ms,omitempty"`
	StreamedTokenUnits    int64                `json:"streamed_token_units,omitempty"`
	EstimatedOutputTokens int64                `json:"estimated_output_tokens,omitempty"`
	LiveTokensPerSec      float64              `json:"live_tokens_per_sec,omitempty"`
}

// QueuedTurn represents a follow-up prompt waiting in a session's FIFO turn queue.
type QueuedTurn struct {
	QueueID     string                       `json:"queue_id"`
	SessionID   string                       `json:"session_id"`
	Prompt      string                       `json:"prompt"`
	Attachments []protocol.ContextAttachment `json:"attachments,omitempty"`
	Interrupt   bool                         `json:"interrupt,omitempty"`
	CreatedAt   time.Time                    `json:"created_at"`
}

// SessionTimeline holds the projected transcript, thoughts, worklog, tool calls,
// peer messages, queued follow-up prompts, and unconfirmed optimistic bubbles for a session.
type SessionTimeline struct {
	SessionID          string                        `json:"session_id"`
	TimelineIncomplete bool                          `json:"timeline_incomplete,omitempty"`
	Messages           []TimelineMessage             `json:"messages"`
	Thoughts           []ThoughtBlock                `json:"thoughts"`
	WorkLog            []protocol.WorkLogPayload     `json:"work_log"`
	ToolCalls          []ToolCallState               `json:"tool_calls"`
	ActivitySummary    *ActivitySummary              `json:"activity_summary,omitempty"`
	PeerMessages       []protocol.PeerMessage        `json:"peer_messages,omitempty"`
	QueuedTurns        []QueuedTurn                  `json:"queued_turns,omitempty"`
	Optimistic         []OptimisticMessage           `json:"optimistic"`
	Turns              map[string]TurnSummary        `json:"turns,omitempty"`
	LastError          *protocol.SessionErrorPayload `json:"last_error,omitempty"`
	// Mobile partial-snapshot markers. Cleared by the bridge after merge; full
	// snapshots leave them at the zero value so they stay off the wire.
	MessagesDeltaOnly bool              `json:"messages_delta_only,omitempty"`
	ThoughtsDeltaOnly bool              `json:"thoughts_delta_only,omitempty"`
	ContentAppends    map[string]string `json:"content_appends,omitempty"`
}

// StateSnapshot is an immutable, deep-copied projection across all hosts & sessions,
// safe for lock-free reads from 120fps render loops and mobile UI threads.
type StateSnapshot struct {
	Hosts           []HostState                            `json:"hosts"`
	Projects        []protocol.Project                     `json:"projects"`
	Worktrees       map[string][]protocol.WorktreeInfo     `json:"worktrees"`
	Branches        map[string][]protocol.BranchRef        `json:"branches"`
	WorktreeFiles   map[string][]string                    `json:"worktree_files"`
	Sessions        map[string]protocol.Session            `json:"sessions"`
	SessionCommands map[string][]protocol.SlashCommand     `json:"session_commands"`
	Timelines       map[string]*SessionTimeline            `json:"timelines"`
	Diffs           map[string]protocol.DiffUpdatedPayload `json:"diffs"`
	Plans           map[string][]protocol.PlanStep         `json:"plans"`
	Approvals       map[string][]protocol.ApprovalRequest  `json:"approvals"`
	PeerOverlaps    map[string][]protocol.FileOverlap      `json:"peer_overlaps"`
	PeerPresences   map[string]protocol.PeerPresence       `json:"peer_presences"`
	PeerPolicies    map[string]protocol.PeerPolicy         `json:"peer_policies"`
}

// AllApprovals returns a flattened Global Approval Queue across all hosts and sessions
// ordered chronologically by CreatedAt (with ApprovalID tie-breaker).
func (s StateSnapshot) AllApprovals() []protocol.ApprovalRequest {
	var all []protocol.ApprovalRequest
	for _, list := range s.Approvals {
		for _, req := range list {
			all = append(all, cloneApprovalRequest(req))
		}
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].CreatedAt.Equal(all[j].CreatedAt) {
			return all[i].ApprovalID < all[j].ApprovalID
		}
		return all[i].CreatedAt.Before(all[j].CreatedAt)
	})
	return all
}

// HostByID looks up a HostState inside StateSnapshot by hostID.
func (s StateSnapshot) HostByID(hostID string) (HostState, bool) {
	for _, hs := range s.Hosts {
		if hs.Host.ID == hostID {
			return cloneHostState(hs), true
		}
	}
	return HostState{}, false
}

// IsGitProject reports whether projectID is tracked by Git. Unknown project IDs
// default to true for backwards compatibility with partial snapshots.
func (s StateSnapshot) IsGitProject(projectID string) bool {
	pid := strings.TrimSpace(projectID)
	if pid == "" {
		return true
	}
	for _, p := range s.Projects {
		if p.ID == pid {
			return p.IsGit()
		}
	}
	return true
}

// IsGitSession reports whether sessionID belongs to a Git-tracked project.
func (s StateSnapshot) IsGitSession(sessionID string) bool {
	sid := strings.TrimSpace(sessionID)
	if sid == "" {
		return true
	}
	sess, ok := s.Sessions[sid]
	if !ok {
		return true
	}
	return s.IsGitProject(sess.ProjectID)
}

// DiffForWorktree looks up a DiffUpdatedPayload either directly under worktreeID
// or on a session whose diff payload references worktreeID.
func (s StateSnapshot) DiffForWorktree(worktreeID string) (protocol.DiffUpdatedPayload, bool) {
	if d, ok := s.Diffs[worktreeID]; ok {
		return cloneDiffPayload(d), true
	}
	for _, d := range s.Diffs {
		if d.WorktreeID == worktreeID {
			return cloneDiffPayload(d), true
		}
	}
	return protocol.DiffUpdatedPayload{}, false
}

// SessionsInWorktree returns all projected sessions bound to worktreeID,
// sorted by UpdatedAt descending with ID ascending as tie-breaker.
func (s StateSnapshot) SessionsInWorktree(worktreeID string) []protocol.Session {
	if worktreeID == "" {
		return nil
	}
	var out []protocol.Session
	for _, sess := range s.Sessions {
		if sess.WorktreeID == worktreeID {
			out = append(out, sess)
		}
	}
	sortSessionsByUpdatedDesc(out)
	return out
}

// OverlapsForSession returns deep-copied FileOverlap records involving sessionID
// within its project (falling back across projected projects if session metadata
// is not yet hydrated), ordered deterministically to avoid UI jitter.
func (s StateSnapshot) OverlapsForSession(sessionID string) []protocol.FileOverlap {
	sid := strings.TrimSpace(sessionID)
	if sid == "" || len(s.PeerOverlaps) == 0 {
		return nil
	}

	var projectID string
	if sess, ok := s.Sessions[sid]; ok {
		projectID = strings.TrimSpace(sess.ProjectID)
	}
	if projectID == "" {
		if pres, ok := s.PeerPresences[sid]; ok {
			projectID = strings.TrimSpace(pres.ProjectID)
		}
	}

	var out []protocol.FileOverlap
	appendMatching := func(list []protocol.FileOverlap) {
		for _, ov := range list {
			if slices.Contains(ov.SessionIDs, sid) {
				out = append(out, cloneFileOverlap(ov))
			}
		}
	}

	if projectID != "" {
		appendMatching(s.PeerOverlaps[projectID])
	} else {
		projectIDs := make([]string, 0, len(s.PeerOverlaps))
		for pid := range s.PeerOverlaps {
			projectIDs = append(projectIDs, pid)
		}
		sort.Strings(projectIDs)
		for _, pid := range projectIDs {
			appendMatching(s.PeerOverlaps[pid])
		}
	}

	sortFileOverlaps(out)
	return out
}

// PeerPolicyForProject looks up the effective PeerPolicy for projectID, falling back
// to the host-level policy keyed by hostID when no project override is projected.
func (s StateSnapshot) PeerPolicyForProject(hostID, projectID string) (protocol.PeerPolicy, bool) {
	if pid := strings.TrimSpace(projectID); pid != "" {
		if pol, ok := s.PeerPolicies[pid]; ok {
			return pol, true
		}
	}
	if hid := strings.TrimSpace(hostID); hid != "" {
		if pol, ok := s.PeerPolicies[hid]; ok {
			return pol, true
		}
	}
	return protocol.PeerPolicy{}, false
}

func sortSessionsByUpdatedDesc(list []protocol.Session) {
	sort.Slice(list, func(i, j int) bool {
		if list[i].Pinned != list[j].Pinned {
			return list[i].Pinned
		}
		if list[i].UpdatedAt.Equal(list[j].UpdatedAt) {
			return list[i].ID < list[j].ID
		}
		return list[i].UpdatedAt.After(list[j].UpdatedAt)
	})
}

type optimisticRecord struct {
	hostID      string
	liveEpoch   uint64
	msg         OptimisticMessage
	startParams *protocol.StartTurnParams
	steerParams *protocol.SteerTurnParams
	sendParams  *protocol.SendTurnParams
}

type cachedActivityEntry struct {
	rev     uint64
	harness protocol.HarnessKind
	model   string
	effort  string
	summary *ActivitySummary
}

type sequencedDeltaChunk struct {
	seq  uint64
	text string
}

type deltaBufEntry struct {
	b          strings.Builder
	idx        int
	firstSeq   uint64
	maxSeq     uint64
	maxRunes   int
	outOfOrder bool
	chunks     []sequencedDeltaChunk
}

func (e *deltaBufEntry) appendSeq(seq uint64, delta string) {
	if delta == "" {
		return
	}
	if !e.outOfOrder && (seq == 0 || e.maxSeq == 0 || seq >= e.maxSeq) {
		e.b.WriteString(delta)
		if e.maxRunes > 0 && e.b.Len() > e.maxRunes*8 {
			bounded := appendBoundedToolOutput("", e.b.String(), e.maxRunes)
			e.b.Reset()
			e.b.WriteString(bounded)
		}
		if seq > 0 {
			if e.firstSeq == 0 {
				e.firstSeq = seq
			}
			if seq > e.maxSeq {
				e.maxSeq = seq
			}
		}
		return
	}
	if !e.outOfOrder {
		if existing := e.b.String(); existing != "" {
			e.chunks = []sequencedDeltaChunk{{seq: e.firstSeq, text: existing}}
		}
		e.b.Reset()
		e.outOfOrder = true
	}
	e.chunks = append(e.chunks, sequencedDeltaChunk{seq: seq, text: delta})
	if seq > 0 {
		if e.firstSeq == 0 || seq < e.firstSeq {
			e.firstSeq = seq
		}
		if seq > e.maxSeq {
			e.maxSeq = seq
		}
	}
	if len(e.chunks) > maxDeltaBufChunks {
		e.compactChunks()
	}
}

func (e *deltaBufEntry) compactChunks() {
	if len(e.chunks) <= maxDeltaBufChunks {
		return
	}
	sort.SliceStable(e.chunks, func(i, j int) bool {
		return e.chunks[i].seq < e.chunks[j].seq
	})

	// Pass 1: merge contiguous seq runs without altering relative ordering.
	compacted := make([]sequencedDeltaChunk, 0, min(len(e.chunks), maxDeltaBufChunks))
	var runBuf strings.Builder
	runStartSeq := e.chunks[0].seq
	runLastSeq := e.chunks[0].seq
	runBuf.WriteString(e.chunks[0].text)
	flushRun := func() {
		txt := runBuf.String()
		if e.maxRunes > 0 {
			txt = appendBoundedToolOutput("", txt, e.maxRunes)
		}
		compacted = append(compacted, sequencedDeltaChunk{seq: runStartSeq, text: txt})
		runBuf.Reset()
	}
	for _, ch := range e.chunks[1:] {
		if ch.seq <= runLastSeq+1 {
			runBuf.WriteString(ch.text)
			if ch.seq > runLastSeq {
				runLastSeq = ch.seq
			}
			continue
		}
		flushRun()
		runStartSeq = ch.seq
		runLastSeq = ch.seq
		runBuf.WriteString(ch.text)
	}
	flushRun()

	// Pass 2: if non-contiguous chunks still exceed maxDeltaBufChunks, pair-merge
	// adjacent chunks so out-of-order buffers remain strictly bounded.
	for len(compacted) > maxDeltaBufChunks {
		paired := make([]sequencedDeltaChunk, 0, (len(compacted)+1)/2)
		for i := 0; i < len(compacted); i += 2 {
			if i+1 < len(compacted) {
				merged := compacted[i].text + compacted[i+1].text
				if e.maxRunes > 0 {
					merged = appendBoundedToolOutput("", merged, e.maxRunes)
				}
				paired = append(paired, sequencedDeltaChunk{
					seq:  compacted[i].seq,
					text: merged,
				})
			} else {
				paired = append(paired, compacted[i])
			}
		}
		compacted = paired
	}
	e.chunks = compacted
}

func (e *deltaBufEntry) renderString() string {
	if !e.outOfOrder {
		return e.b.String()
	}
	sort.SliceStable(e.chunks, func(i, j int) bool {
		return e.chunks[i].seq < e.chunks[j].seq
	})
	e.b.Reset()
	for _, ch := range e.chunks {
		e.b.WriteString(ch.text)
	}
	return e.b.String()
}

func (e *deltaBufEntry) renderBoundedToolOutput(maxRunes int) string {
	if !e.outOfOrder {
		return appendBoundedToolOutput("", e.b.String(), maxRunes)
	}
	sort.SliceStable(e.chunks, func(i, j int) bool {
		return e.chunks[i].seq < e.chunks[j].seq
	})
	out := ""
	for _, ch := range e.chunks {
		out = appendBoundedToolOutput(out, ch.text, maxRunes)
	}
	return out
}

type sessionDeltaBuffers struct {
	msg     map[string]*deltaBufEntry
	thought map[string]*deltaBufEntry
	toolOut map[string]*deltaBufEntry
}

type seqRange struct {
	lo uint64
	hi uint64
}

type resolvedApprovalRecord struct {
	seq      uint64
	decision string
}

type queueEntryState struct {
	seq     uint64
	removed bool
}

type projectionStore struct {
	projects                         map[string]protocol.Project
	projectHosts                     map[string]string
	worktrees                        map[string][]protocol.WorktreeInfo
	branches                         map[string][]protocol.BranchRef
	worktreeFiles                    map[string][]string
	sessions                         map[string]protocol.Session
	sessionCommands                  map[string][]protocol.SlashCommand
	timelines                        map[string]*SessionTimeline
	diffs                            map[string]protocol.DiffUpdatedPayload
	plans                            map[string][]protocol.PlanStep
	approvals                        map[string][]protocol.ApprovalRequest
	approvalHosts                    map[string]string
	optimistic                       map[string]*optimisticRecord
	peerOverlaps                     map[string][]protocol.FileOverlap
	peerPresences                    map[string]protocol.PeerPresence
	peerPolicies                     map[string]protocol.PeerPolicy
	peerPolicyExplicit               map[string]bool
	sessionLastProjectedSeq          map[string]uint64
	sessionLatestStatus              map[string]protocol.SessionStatus
	sessionStatusSeq                 map[string]uint64
	sessionLastTurnHarnessSeq        map[string]uint64
	sessionSyntheticPlaceholder      map[string]bool
	sessionAppliedSeqs               map[string]map[uint64]uint64
	sessionAppliedFloor              map[string]uint64
	sessionLiveStartSeq              map[string]uint64
	sessionLiveAppliedRange          map[string]seqRange
	sessionFirstSeq                  map[string]seqFingerprint
	sessionBackfilled                map[string]bool
	sessionBackfillCursor            map[string]uint64
	sessionSawCreate                 map[string]bool
	sessionMissingHistory            map[string]bool
	sessionResolvedApprovals         map[string]map[string]resolvedApprovalRecord
	sessionApprovalsClearedSeq       map[string]uint64
	sessionAuthoritativeApprovalsSeq map[string]uint64
	sessionLastErrorSeq              map[string]uint64
	sessionErrorClearedSeq           map[string]uint64
	sessionPlanSeq                   map[string]uint64
	sessionDiffSeq                   map[string]uint64
	sessionQueueState                map[string]map[string]queueEntryState
	workLogProgress                  map[string]map[string][]CollabUpdate
	workLogMaxSeq                    map[string]map[string]uint64
	turnStreamTrack                  map[string]*turnStreamTracker
	archivedTimelineOrder            []string
	archivedTimelineHosts            map[string]string
	hydratedTimelineOrder            []string

	// Per-session revision counters & lazy ActivitySummary cache.
	// Lock ordering invariant: Pool.mu -> activityCacheMu (never reverse).
	sessionRev       map[string]uint64
	worktreeFilesRev uint64
	activityRev      map[string]uint64
	activityCacheMu  sync.Mutex
	activityCache    map[string]cachedActivityEntry

	// Amortized O(N) streaming/replay delta buffers (only mutated under Pool.mu.Lock).
	batchDepth         int
	deltaBufs          map[string]*sessionDeltaBuffers
	dirtyDeltaSessions map[string]struct{}

	// mobileClient drops oversized diff patches at ingest. Desktop keeps them.
	mobileClient bool
}

type seqFingerprint struct {
	seq uint64
	fp  uint64
}

const (
	maxSessionAppliedSeqWindow     = 512
	maxProjectedToolOutputRunes    = 4096
	maxProjectedToolInputBytes     = 4096
	maxArchivedTimelines           = 2
	mobileMaxHydratedIdleTimelines = 12
	mobileTrimKeepIdleTimelines    = 2
	maxDeltaBufChunks              = 256
)

type turnStreamTracker struct {
	samples          []turnStreamSample
	lastToolAt       time.Time
	lastRateSampleAt time.Time
}

func newProjectionStore() *projectionStore {
	return &projectionStore{
		projects:                         make(map[string]protocol.Project),
		projectHosts:                     make(map[string]string),
		worktrees:                        make(map[string][]protocol.WorktreeInfo),
		branches:                         make(map[string][]protocol.BranchRef),
		worktreeFiles:                    make(map[string][]string),
		sessions:                         make(map[string]protocol.Session),
		sessionCommands:                  make(map[string][]protocol.SlashCommand),
		timelines:                        make(map[string]*SessionTimeline),
		diffs:                            make(map[string]protocol.DiffUpdatedPayload),
		plans:                            make(map[string][]protocol.PlanStep),
		approvals:                        make(map[string][]protocol.ApprovalRequest),
		approvalHosts:                    make(map[string]string),
		optimistic:                       make(map[string]*optimisticRecord),
		peerOverlaps:                     make(map[string][]protocol.FileOverlap),
		peerPresences:                    make(map[string]protocol.PeerPresence),
		peerPolicies:                     make(map[string]protocol.PeerPolicy),
		peerPolicyExplicit:               make(map[string]bool),
		sessionLastProjectedSeq:          make(map[string]uint64),
		sessionLatestStatus:              make(map[string]protocol.SessionStatus),
		sessionStatusSeq:                 make(map[string]uint64),
		sessionLastTurnHarnessSeq:        make(map[string]uint64),
		sessionSyntheticPlaceholder:      make(map[string]bool),
		sessionAppliedSeqs:               make(map[string]map[uint64]uint64),
		sessionAppliedFloor:              make(map[string]uint64),
		sessionLiveStartSeq:              make(map[string]uint64),
		sessionLiveAppliedRange:          make(map[string]seqRange),
		sessionFirstSeq:                  make(map[string]seqFingerprint),
		sessionBackfilled:                make(map[string]bool),
		sessionBackfillCursor:            make(map[string]uint64),
		sessionSawCreate:                 make(map[string]bool),
		sessionMissingHistory:            make(map[string]bool),
		sessionResolvedApprovals:         make(map[string]map[string]resolvedApprovalRecord),
		sessionApprovalsClearedSeq:       make(map[string]uint64),
		sessionAuthoritativeApprovalsSeq: make(map[string]uint64),
		sessionLastErrorSeq:              make(map[string]uint64),
		sessionErrorClearedSeq:           make(map[string]uint64),
		sessionPlanSeq:                   make(map[string]uint64),
		sessionDiffSeq:                   make(map[string]uint64),
		sessionQueueState:                make(map[string]map[string]queueEntryState),
		workLogProgress:                  make(map[string]map[string][]CollabUpdate),
		workLogMaxSeq:                    make(map[string]map[string]uint64),
		turnStreamTrack:                  make(map[string]*turnStreamTracker),
		archivedTimelineHosts:            make(map[string]string),
		sessionRev:                       make(map[string]uint64),
		activityRev:                      make(map[string]uint64),
		activityCache:                    make(map[string]cachedActivityEntry),
		deltaBufs:                        make(map[string]*sessionDeltaBuffers),
		dirtyDeltaSessions:               make(map[string]struct{}),
	}
}

func (ps *projectionStore) projectIsGitLocked(projectID string) bool {
	pid := strings.TrimSpace(projectID)
	if pid == "" {
		return true
	}
	if p, ok := ps.projects[pid]; ok {
		return p.IsGit()
	}
	return true
}

func (ps *projectionStore) sessionIsGitLocked(sessionID string) bool {
	sid := strings.TrimSpace(sessionID)
	if sid == "" {
		return true
	}
	if s, ok := ps.sessions[sid]; ok {
		return ps.projectIsGitLocked(s.ProjectID)
	}
	return true
}

func (ps *projectionStore) worktreeIsGitLocked(worktreeID string) bool {
	wtID := strings.TrimSpace(worktreeID)
	if wtID == "" {
		return true
	}
	for pid, list := range ps.worktrees {
		for _, wt := range list {
			if strings.TrimSpace(wt.ID) == wtID {
				return ps.projectIsGitLocked(pid)
			}
		}
	}
	for _, s := range ps.sessions {
		if strings.TrimSpace(s.WorktreeID) == wtID {
			return ps.projectIsGitLocked(s.ProjectID)
		}
	}
	return true
}

func (ps *projectionStore) bumpSessionRev(sessionID string) {
	sid := strings.TrimSpace(sessionID)
	if sid == "" {
		return
	}
	ps.sessionRev[sid]++
}

func (ps *projectionStore) bumpActivityRev(sessionID string) {
	sid := strings.TrimSpace(sessionID)
	if sid == "" {
		return
	}
	ps.activityRev[sid]++
	ps.sessionRev[sid]++
}

func (ps *projectionStore) bumpWorktreeFilesRev() {
	ps.worktreeFilesRev++
}

func (ps *projectionStore) bumpProjectSessionsRev(projectID string) {
	pid := strings.TrimSpace(projectID)
	if pid == "" {
		return
	}
	for sid, sess := range ps.sessions {
		if strings.TrimSpace(sess.ProjectID) == pid {
			ps.sessionRev[sid]++
		}
	}
}

func (ps *projectionStore) bumpWorktreeSessionsRev(worktreeID string) {
	wtID := strings.TrimSpace(worktreeID)
	if wtID == "" {
		return
	}
	for sid, sess := range ps.sessions {
		if strings.TrimSpace(sess.WorktreeID) == wtID {
			ps.sessionRev[sid]++
		}
	}
}

func (ps *projectionStore) cachedActivitySummary(sid string, tl *SessionTimeline) *ActivitySummary {
	if tl == nil {
		return nil
	}
	if len(tl.ToolCalls) == 0 && len(tl.WorkLog) == 0 {
		if tl.ActivitySummary != nil {
			return cloneActivitySummary(tl.ActivitySummary)
		}
		return nil
	}
	var (
		sessHarness protocol.HarnessKind
		sessModel   string
		sessEffort  string
	)
	if sess, ok := ps.sessions[sid]; ok {
		sessHarness = sess.Harness
		sessModel = sess.Model
		sessEffort = sess.ReasoningEffort
	}
	curRev := ps.activityRev[sid]
	if curRev > 0 {
		ps.activityCacheMu.Lock()
		if entry, ok := ps.activityCache[sid]; ok &&
			entry.rev == curRev &&
			entry.harness == sessHarness &&
			entry.model == sessModel &&
			entry.effort == sessEffort &&
			entry.summary != nil {
			cached := entry.summary
			ps.activityCacheMu.Unlock()
			return cloneActivitySummary(cached)
		}
		ps.activityCacheMu.Unlock()
	}

	sum := SummarizeActivity(tl.ToolCalls, tl.WorkLog)
	enrichActivitySummaryForTimeline(sum.Items, tl, sessHarness, sessModel, sessEffort)
	if progressByKey := ps.workLogProgress[sid]; len(progressByKey) > 0 {
		applyWorkLogProgressUpdates(sum.Items, progressByKey)
	}
	if curRev > 0 {
		ps.activityCacheMu.Lock()
		if existing, ok := ps.activityCache[sid]; !ok ||
			existing.rev != curRev ||
			existing.harness != sessHarness ||
			existing.model != sessModel ||
			existing.effort != sessEffort {
			ps.activityCache[sid] = cachedActivityEntry{
				rev:     curRev,
				harness: sessHarness,
				model:   sessModel,
				effort:  sessEffort,
				summary: &sum,
			}
		}
		ps.activityCacheMu.Unlock()
		return cloneActivitySummary(&sum)
	}
	return &sum
}

func enrichActivitySummaryForTimeline(
	items []ActivityItem,
	tl *SessionTimeline,
	sessionHarness protocol.HarnessKind,
	sessionModel string,
	sessionEffort string,
) {
	if len(items) == 0 {
		return
	}
	for i := range items {
		if items[i].Collab == nil {
			continue
		}
		effHarness := sessionHarness
		effModel := sessionModel
		effEffort := sessionEffort
		if tl != nil {
			if tid := strings.TrimSpace(items[i].TurnID); tid != "" {
				if th := turnHarnessForTimeline(tl, tid); th != "" {
					effHarness = th
				}
				if ts, ok := tl.Turns[tid]; ok && strings.TrimSpace(ts.Model) != "" {
					effModel = strings.TrimSpace(ts.Model)
				}
			}
		}
		if effHarness != sessionHarness || (effModel != "" && sessionModel != "" && effModel != sessionModel) {
			effEffort = ""
		}
		EnrichSubagentCollabContext(items[i:i+1], effHarness, effModel, effEffort)
	}
}

func (ps *projectionStore) beginEventBatch() {
	ps.batchDepth++
}

func (ps *projectionStore) endEventBatch() {
	if ps.batchDepth <= 0 {
		return
	}
	ps.batchDepth--
	if ps.batchDepth > 0 || len(ps.dirtyDeltaSessions) == 0 {
		return
	}
	for sid := range ps.dirtyDeltaSessions {
		ps.flushSessionDeltaBufs(sid)
		delete(ps.dirtyDeltaSessions, sid)
	}
}

func (ps *projectionStore) ensureDeltaBufs(sid string) *sessionDeltaBuffers {
	bufs := ps.deltaBufs[sid]
	if bufs == nil {
		bufs = &sessionDeltaBuffers{}
		ps.deltaBufs[sid] = bufs
	}
	return bufs
}

func (ps *projectionStore) appendMessageDelta(sid string, tl *SessionTimeline, idx int, seq uint64, delta string) {
	if delta == "" {
		return
	}
	msgID := tl.Messages[idx].ID
	bufs := ps.ensureDeltaBufs(sid)
	if bufs.msg == nil {
		bufs.msg = make(map[string]*deltaBufEntry, 2)
	}
	entry := bufs.msg[msgID]
	if entry == nil {
		existingSeq := tl.Messages[idx].Seq
		existingMaxSeq := max(tl.Messages[idx].Seq, tl.Messages[idx].LastSeq)
		entry = &deltaBufEntry{
			idx:      idx,
			firstSeq: existingSeq,
			maxSeq:   existingMaxSeq,
		}
		if existing := tl.Messages[idx].Content; existing != "" {
			entry.b.Grow(len(existing) + len(delta))
			entry.b.WriteString(existing)
		}
		bufs.msg[msgID] = entry
	} else {
		entry.idx = idx
	}
	entry.appendSeq(seq, delta)
	if ps.batchDepth == 0 {
		tl.Messages[idx].Content = entry.renderString()
	} else {
		ps.dirtyDeltaSessions[sid] = struct{}{}
	}
}

func (ps *projectionStore) appendThoughtDelta(sid string, tl *SessionTimeline, idx int, seq uint64, delta string) {
	if delta == "" {
		return
	}
	thID := tl.Thoughts[idx].ThoughtID
	bufs := ps.ensureDeltaBufs(sid)
	if bufs.thought == nil {
		bufs.thought = make(map[string]*deltaBufEntry, 2)
	}
	entry := bufs.thought[thID]
	if entry == nil {
		existingSeq := tl.Thoughts[idx].Seq
		existingMaxSeq := max(tl.Thoughts[idx].Seq, tl.Thoughts[idx].LastSeq)
		entry = &deltaBufEntry{
			idx:      idx,
			firstSeq: existingSeq,
			maxSeq:   existingMaxSeq,
		}
		if existing := tl.Thoughts[idx].Content; existing != "" {
			entry.b.Grow(len(existing) + len(delta))
			entry.b.WriteString(existing)
		}
		bufs.thought[thID] = entry
	} else {
		entry.idx = idx
	}
	entry.appendSeq(seq, delta)
	if ps.batchDepth == 0 {
		tl.Thoughts[idx].Content = entry.renderString()
	} else {
		ps.dirtyDeltaSessions[sid] = struct{}{}
	}
}

func toolOutputBufKey(turnID, toolCallID string) string {
	return strings.TrimSpace(turnID) + "\x00" + strings.TrimSpace(toolCallID)
}

func (ps *projectionStore) preserveToolOutputSeqBeforeLowering(sid string, idx int, turnID, toolCallID string, origSeq, origMaxSeq uint64, output string) {
	if output == "" {
		return
	}
	key := toolOutputBufKey(turnID, toolCallID)
	if bufs := ps.deltaBufs[sid]; bufs != nil && bufs.toolOut != nil {
		if existing := bufs.toolOut[key]; existing != nil {
			existing.idx = idx
			return
		}
	}
	bufs := ps.ensureDeltaBufs(sid)
	if bufs.toolOut == nil {
		bufs.toolOut = make(map[string]*deltaBufEntry, 2)
	}
	entry := &deltaBufEntry{
		idx:      idx,
		firstSeq: origSeq,
		maxSeq:   origMaxSeq,
		maxRunes: maxProjectedToolOutputRunes,
	}
	entry.b.WriteString(output)
	bufs.toolOut[key] = entry
}

func (ps *projectionStore) appendToolOutputDelta(sid string, tl *SessionTimeline, idx int, seq uint64, delta string) {
	if delta == "" {
		return
	}
	tc := &tl.ToolCalls[idx]
	tcMaxSeq := max(tc.Seq, tc.LastSeq)
	key := toolOutputBufKey(tc.TurnID, tc.ToolCallID)
	var existingEntry *deltaBufEntry
	if bufs := ps.deltaBufs[sid]; bufs != nil && bufs.toolOut != nil {
		existingEntry = bufs.toolOut[key]
	}
	if existingEntry == nil && (seq == 0 || tcMaxSeq == 0 || seq >= tcMaxSeq) {
		tc.Output = appendBoundedToolOutput(tc.Output, delta, maxProjectedToolOutputRunes)
		return
	}
	bufs := ps.ensureDeltaBufs(sid)
	if bufs.toolOut == nil {
		bufs.toolOut = make(map[string]*deltaBufEntry, 2)
	}
	entry := existingEntry
	if entry == nil {
		entry = &deltaBufEntry{
			idx:      idx,
			firstSeq: tc.Seq,
			maxSeq:   tcMaxSeq,
			maxRunes: maxProjectedToolOutputRunes,
		}
		if tc.Output != "" {
			entry.b.WriteString(tc.Output)
		}
		bufs.toolOut[key] = entry
	} else {
		entry.idx = idx
	}
	entry.appendSeq(seq, delta)
	if ps.batchDepth == 0 {
		tc.Output = entry.renderBoundedToolOutput(maxProjectedToolOutputRunes)
	} else {
		ps.dirtyDeltaSessions[sid] = struct{}{}
	}
}

func (ps *projectionStore) finalizeToolOutputDeltaBuf(sid string, tl *SessionTimeline, idx int) {
	bufs := ps.deltaBufs[sid]
	if bufs == nil || bufs.toolOut == nil || tl == nil || idx < 0 || idx >= len(tl.ToolCalls) {
		return
	}
	key := toolOutputBufKey(tl.ToolCalls[idx].TurnID, tl.ToolCalls[idx].ToolCallID)
	if entry := bufs.toolOut[key]; entry != nil {
		tl.ToolCalls[idx].Output = entry.renderBoundedToolOutput(maxProjectedToolOutputRunes)
		delete(bufs.toolOut, key)
		if len(bufs.msg) == 0 && len(bufs.thought) == 0 && len(bufs.toolOut) == 0 {
			delete(ps.deltaBufs, sid)
		}
	}
}

func (ps *projectionStore) dropMessageDeltaBuf(sid, msgID string) {
	if bufs := ps.deltaBufs[sid]; bufs != nil && bufs.msg != nil {
		delete(bufs.msg, msgID)
		if len(bufs.msg) == 0 && len(bufs.thought) == 0 && len(bufs.toolOut) == 0 {
			delete(ps.deltaBufs, sid)
		}
	}
}

func (ps *projectionStore) finalizeMessageDeltaBuf(sid string, tl *SessionTimeline, idx int) {
	bufs := ps.deltaBufs[sid]
	if bufs == nil || bufs.msg == nil {
		return
	}
	msgID := tl.Messages[idx].ID
	if entry := bufs.msg[msgID]; entry != nil {
		tl.Messages[idx].Content = entry.renderString()
		delete(bufs.msg, msgID)
		if len(bufs.msg) == 0 && len(bufs.thought) == 0 && len(bufs.toolOut) == 0 {
			delete(ps.deltaBufs, sid)
		}
	}
}

func (ps *projectionStore) finalizeThoughtDeltaBuf(sid string, tl *SessionTimeline, idx int) {
	bufs := ps.deltaBufs[sid]
	if bufs == nil || bufs.thought == nil {
		return
	}
	thID := tl.Thoughts[idx].ThoughtID
	if entry := bufs.thought[thID]; entry != nil {
		tl.Thoughts[idx].Content = entry.renderString()
		delete(bufs.thought, thID)
		if len(bufs.msg) == 0 && len(bufs.thought) == 0 && len(bufs.toolOut) == 0 {
			delete(ps.deltaBufs, sid)
		}
	}
}

func (ps *projectionStore) flushSessionDeltaBufs(sid string) {
	bufs := ps.deltaBufs[sid]
	if bufs == nil {
		return
	}
	tl := ps.timelines[sid]
	if tl == nil {
		delete(ps.deltaBufs, sid)
		return
	}
	for msgID, entry := range bufs.msg {
		idx := -1
		if entry.idx >= 0 && entry.idx < len(tl.Messages) && tl.Messages[entry.idx].ID == msgID {
			idx = entry.idx
		} else {
			for i := len(tl.Messages) - 1; i >= 0; i-- {
				if tl.Messages[i].ID == msgID {
					idx = i
					entry.idx = i
					break
				}
			}
		}
		if idx >= 0 {
			tl.Messages[idx].Content = entry.renderString()
			if !tl.Messages[idx].Streaming {
				delete(bufs.msg, msgID)
			}
		} else {
			delete(bufs.msg, msgID)
		}
	}
	for thID, entry := range bufs.thought {
		idx := -1
		if entry.idx >= 0 && entry.idx < len(tl.Thoughts) && tl.Thoughts[entry.idx].ThoughtID == thID {
			idx = entry.idx
		} else {
			for i := len(tl.Thoughts) - 1; i >= 0; i-- {
				if tl.Thoughts[i].ThoughtID == thID {
					idx = i
					entry.idx = i
					break
				}
			}
		}
		if idx >= 0 {
			tl.Thoughts[idx].Content = entry.renderString()
			if tl.Thoughts[idx].Completed {
				delete(bufs.thought, thID)
			}
		} else {
			delete(bufs.thought, thID)
		}
	}
	for key, entry := range bufs.toolOut {
		idx := -1
		if entry.idx >= 0 && entry.idx < len(tl.ToolCalls) && toolOutputBufKey(tl.ToolCalls[entry.idx].TurnID, tl.ToolCalls[entry.idx].ToolCallID) == key {
			idx = entry.idx
		} else {
			for i := len(tl.ToolCalls) - 1; i >= 0; i-- {
				if toolOutputBufKey(tl.ToolCalls[i].TurnID, tl.ToolCalls[i].ToolCallID) == key {
					idx = i
					entry.idx = i
					break
				}
			}
		}
		if idx >= 0 {
			tl.ToolCalls[idx].Output = entry.renderBoundedToolOutput(maxProjectedToolOutputRunes)
			if !IsToolCallActive(tl.ToolCalls[idx].Status) {
				delete(bufs.toolOut, key)
			}
		} else {
			delete(bufs.toolOut, key)
		}
	}
	if len(bufs.msg) == 0 && len(bufs.thought) == 0 && len(bufs.toolOut) == 0 {
		delete(ps.deltaBufs, sid)
	}
}

func (ps *projectionStore) finalizeAllSessionDeltaBufs(sid string, tl *SessionTimeline) {
	if tl != nil {
		ps.flushSessionDeltaBufs(sid)
	}
	delete(ps.deltaBufs, sid)
	delete(ps.dirtyDeltaSessions, sid)
}

func (ps *projectionStore) SetWorktreeFiles(key string, files []string) {
	key = strings.TrimSpace(key)
	if key == "" {
		return
	}
	if files == nil {
		ps.worktreeFiles[key] = []string{}
		ps.bumpWorktreeFilesRev()
		return
	}
	ps.worktreeFiles[key] = slices.Clone(files)
	ps.bumpWorktreeFilesRev()
}

func (ps *projectionStore) SetSessionCommands(sessionID string, cmds []protocol.SlashCommand) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return
	}
	ps.sessionCommands[sessionID] = cloneSlashCommands(cmds)
	ps.bumpSessionRev(sessionID)
}

func (ps *projectionStore) ensureTimeline(sessionID string) *SessionTimeline {
	tl, ok := ps.timelines[sessionID]
	if !ok {
		tl = &SessionTimeline{
			SessionID: sessionID,
			Turns:     make(map[string]TurnSummary),
		}
		ps.timelines[sessionID] = tl
		if ps.sessionRev[sessionID] == 0 {
			ps.sessionRev[sessionID] = 1
		}
	}
	return tl
}

func (ps *projectionStore) putOptimistic(rec *optimisticRecord) {
	ps.optimistic[rec.msg.ClientMsgID] = rec
	tl := ps.ensureTimeline(rec.msg.SessionID)
	for i := range tl.Optimistic {
		if tl.Optimistic[i].ClientMsgID == rec.msg.ClientMsgID {
			tl.Optimistic[i] = rec.msg
			ps.bumpSessionRev(rec.msg.SessionID)
			return
		}
	}
	tl.Optimistic = append(tl.Optimistic, rec.msg)
	ps.bumpSessionRev(rec.msg.SessionID)
}

func (ps *projectionStore) removeOptimistic(sessionID, clientMsgID string) bool {
	if strings.TrimSpace(clientMsgID) == "" {
		return false
	}
	rec, existed := ps.optimistic[clientMsgID]
	delete(ps.optimistic, clientMsgID)

	targetSession := sessionID
	if targetSession == "" && rec != nil {
		targetSession = rec.msg.SessionID
	}
	if tl, ok := ps.timelines[targetSession]; ok {
		idx := slices.IndexFunc(tl.Optimistic, func(m OptimisticMessage) bool {
			return m.ClientMsgID == clientMsgID
		})
		if idx >= 0 {
			tl.Optimistic = slices.Delete(tl.Optimistic, idx, idx+1)
			ps.bumpSessionRev(targetSession)
			return true
		}
	}
	// Also sweep other timelines if sessionID differed.
	for sid, tl := range ps.timelines {
		idx := slices.IndexFunc(tl.Optimistic, func(m OptimisticMessage) bool {
			return m.ClientMsgID == clientMsgID
		})
		if idx >= 0 {
			tl.Optimistic = slices.Delete(tl.Optimistic, idx, idx+1)
			ps.bumpSessionRev(sid)
			return true
		}
	}
	return existed
}

func (ps *projectionStore) setOptimisticFailed(clientMsgID string, failed bool) bool {
	rec, ok := ps.optimistic[clientMsgID]
	if !ok {
		return false
	}
	if rec.msg.DeliveryFailed == failed {
		return false
	}
	rec.msg.DeliveryFailed = failed
	if tl, hasTL := ps.timelines[rec.msg.SessionID]; hasTL {
		for i := range tl.Optimistic {
			if tl.Optimistic[i].ClientMsgID == clientMsgID {
				tl.Optimistic[i].DeliveryFailed = failed
				break
			}
		}
	}
	ps.bumpSessionRev(rec.msg.SessionID)
	return true
}

func (ps *projectionStore) markUnconfirmedOptimisticFailed(hostID string, newLiveEpoch uint64) bool {
	changed := false
	for id, rec := range ps.optimistic {
		if rec.hostID != hostID {
			continue
		}
		if rec.liveEpoch < newLiveEpoch && !rec.msg.DeliveryFailed {
			if ps.setOptimisticFailed(id, true) {
				changed = true
			}
		}
	}
	return changed
}

func eventEnvelopeFingerprint(ev protocol.EventEnvelope) uint64 {
	const (
		offset64 = 14695981039346656037
		prime64  = 1099511628211
	)
	h := uint64(offset64)
	writeStr := func(s string) {
		for i := 0; i < len(s); i++ {
			h ^= uint64(s[i])
			h *= prime64
		}
		h ^= 0xff
		h *= prime64
	}
	writeStr(string(ev.Type))
	writeStr(ev.SessionID)
	writeStr(ev.TurnID)
	tsNano := uint64(ev.Timestamp.UTC().UnixNano())
	for i := 0; i < 8; i++ {
		h ^= uint64(byte(tsNano >> (i * 8)))
		h *= prime64
	}
	for i := 0; i < len(ev.Payload); i++ {
		h ^= uint64(ev.Payload[i])
		h *= prime64
	}
	if h == 0 {
		return 1
	}
	return h
}

func (ps *projectionStore) isDuplicateSessionEvent(sessionID string, ev protocol.EventEnvelope) bool {
	sid := strings.TrimSpace(sessionID)
	if sid == "" || ev.Seq == 0 {
		return false
	}
	return ps.isDuplicateSessionEventFP(sid, ev.Seq, eventEnvelopeFingerprint(ev))
}

func (ps *projectionStore) isDuplicateSessionEventFP(sid string, seq, fp uint64) bool {
	if sid == "" || seq == 0 {
		return false
	}
	if first, ok := ps.sessionFirstSeq[sid]; ok && seq == first.seq {
		return first.fp == fp
	}
	if applied := ps.sessionAppliedSeqs[sid]; applied != nil {
		if prevFP, exists := applied[seq]; exists {
			return prevFP == fp
		}
	}
	if floor := ps.sessionAppliedFloor[sid]; floor > 0 && seq <= floor {
		return true
	}
	if lr, ok := ps.sessionLiveAppliedRange[sid]; ok && seq >= lr.lo && seq <= lr.hi {
		return true
	}
	return false
}

func (ps *projectionStore) checkAndRecordSessionSeq(sessionID string, ev protocol.EventEnvelope) bool {
	sid := strings.TrimSpace(sessionID)
	if sid == "" || ev.Seq == 0 {
		return false
	}
	return ps.checkAndRecordSessionSeqFPWithContext(sid, ev.Seq, eventEnvelopeFingerprint(ev), false, ev.Type == protocol.EventSessionCreated)
}

func (ps *projectionStore) checkAndRecordSessionSeqFP(sid string, seq, fp uint64) bool {
	return ps.checkAndRecordSessionSeqFPWithContext(sid, seq, fp, false, false)
}

func (ps *projectionStore) checkAndRecordSessionSeqFPWithContext(sid string, seq, fp uint64, isBackfill, isCreate bool) bool {
	if sid == "" || seq == 0 {
		return false
	}
	applied := ps.sessionAppliedSeqs[sid]
	if applied == nil {
		applied = make(map[uint64]uint64)
		ps.sessionAppliedSeqs[sid] = applied
	}
	first, hasFirst := ps.sessionFirstSeq[sid]
	resetDetected := false
	if hasFirst && seq == first.seq {
		if first.fp == fp {
			return true
		}
		resetDetected = true
	} else if prevFP, exists := applied[seq]; exists {
		if prevFP == fp {
			return true
		}
		resetDetected = true
	} else if floor := ps.sessionAppliedFloor[sid]; floor > 0 && seq <= floor {
		return true
	} else if lr, ok := ps.sessionLiveAppliedRange[sid]; ok && seq >= lr.lo && seq <= lr.hi {
		return true
	}

	if resetDetected {
		// Sequence reused by a distinct event envelope (remote daemon store wiped/rebuilt):
		// purge stale applied sequence markers >= seq and recompute high-water mark.
		var recomputedMax uint64
		for s := range applied {
			if s >= seq {
				delete(applied, s)
			} else if s > recomputedMax {
				recomputedMax = s
			}
		}
		if ps.sessionAppliedFloor[sid] >= seq {
			if seq > 1 {
				ps.sessionAppliedFloor[sid] = seq - 1
			} else {
				delete(ps.sessionAppliedFloor, sid)
			}
		}
		if ps.sessionAppliedFloor[sid] > recomputedMax {
			recomputedMax = ps.sessionAppliedFloor[sid]
		}
		delete(ps.sessionLiveStartSeq, sid)
		delete(ps.sessionLiveAppliedRange, sid)
		if hasFirst && first.seq >= seq {
			delete(ps.sessionFirstSeq, sid)
		}
		ps.sessionLastProjectedSeq[sid] = recomputedMax
		delete(ps.sessionLatestStatus, sid)
		delete(ps.sessionStatusSeq, sid)
		delete(ps.sessionLastTurnHarnessSeq, sid)
		delete(ps.sessionSyntheticPlaceholder, sid)
		delete(ps.sessionResolvedApprovals, sid)
		delete(ps.sessionApprovalsClearedSeq, sid)
		delete(ps.sessionAuthoritativeApprovalsSeq, sid)
		delete(ps.sessionLastErrorSeq, sid)
		delete(ps.sessionErrorClearedSeq, sid)
		delete(ps.sessionPlanSeq, sid)
		delete(ps.sessionDiffSeq, sid)
		delete(ps.sessionQueueState, sid)
		delete(ps.workLogProgress, sid)
		delete(ps.workLogMaxSeq, sid)
		if sess, ok := ps.sessions[sid]; ok && sess.LastSeq >= seq {
			sess.LastSeq = recomputedMax
			ps.sessions[sid] = sess
			ps.bumpSessionRev(sid)
		}
		ps.sessionBackfilled[sid] = false
		delete(ps.sessionBackfillCursor, sid)
	}

	// Track the earliest live event boundary for sessions that start receiving live
	// events before historical backfill completes, so compacting live applied seqs
	// never raises sessionAppliedFloor across an unbackfilled historical gap.
	if !isBackfill && !isCreate && !ps.sessionBackfilled[sid] && seq > 1 &&
		(!ps.sessionSawCreate[sid] || ps.sessionMissingHistory[sid]) {
		if curLive := ps.sessionLiveStartSeq[sid]; curLive == 0 {
			ps.sessionLiveStartSeq[sid] = seq
		} else if seq < curLive {
			if _, hasRange := ps.sessionLiveAppliedRange[sid]; !hasRange {
				ps.sessionLiveStartSeq[sid] = seq
			}
		}
	}

	applied[seq] = fp
	if curFirst, ok := ps.sessionFirstSeq[sid]; !ok || seq < curFirst.seq {
		ps.sessionFirstSeq[sid] = seqFingerprint{seq: seq, fp: fp}
	}
	if len(applied) > maxSessionAppliedSeqWindow {
		ps.compactSessionAppliedSeqs(sid, applied)
	}
	if seq > ps.sessionLastProjectedSeq[sid] {
		ps.sessionLastProjectedSeq[sid] = seq
	}
	return false
}

func (ps *projectionStore) markSessionBackfilled(sid string) {
	sid = strings.TrimSpace(sid)
	if sid == "" {
		return
	}
	ps.sessionBackfilled[sid] = true
	delete(ps.sessionMissingHistory, sid)
	delete(ps.sessionLiveStartSeq, sid)
	if lr, ok := ps.sessionLiveAppliedRange[sid]; ok {
		if lr.hi > ps.sessionAppliedFloor[sid] {
			ps.sessionAppliedFloor[sid] = lr.hi
		}
		delete(ps.sessionLiveAppliedRange, sid)
		if applied := ps.sessionAppliedSeqs[sid]; applied != nil {
			floor := ps.sessionAppliedFloor[sid]
			for s := range applied {
				if s <= floor {
					delete(applied, s)
				}
			}
		}
	}
	ps.flushSessionDeltaBufs(sid)
}

func (ps *projectionStore) resetSessionSyncState(sid string) {
	sid = strings.TrimSpace(sid)
	if sid == "" {
		return
	}
	delete(ps.sessionStatusSeq, sid)
	delete(ps.sessionLatestStatus, sid)
	delete(ps.sessionLastTurnHarnessSeq, sid)
	delete(ps.sessionSyntheticPlaceholder, sid)
	delete(ps.sessionBackfillCursor, sid)
	delete(ps.sessionBackfilled, sid)
	delete(ps.sessionLiveStartSeq, sid)
	delete(ps.sessionLiveAppliedRange, sid)
	delete(ps.sessionResolvedApprovals, sid)
	delete(ps.sessionApprovalsClearedSeq, sid)
	delete(ps.sessionAuthoritativeApprovalsSeq, sid)
	delete(ps.sessionLastErrorSeq, sid)
	delete(ps.sessionErrorClearedSeq, sid)
	delete(ps.sessionPlanSeq, sid)
	delete(ps.sessionDiffSeq, sid)
	delete(ps.sessionQueueState, sid)
}

func (ps *projectionStore) compactSessionAppliedSeqs(sid string, applied map[uint64]uint64) {
	if len(applied) <= maxSessionAppliedSeqWindow {
		return
	}
	seqs := make([]uint64, 0, len(applied))
	for seq := range applied {
		seqs = append(seqs, seq)
	}
	slices.Sort(seqs)
	// Evict the oldest half of tracked entries while raising sessionAppliedFloor
	// (or sessionLiveAppliedRange for unbackfilled live suffix) so steady-state
	// memory stays O(1) per session without ever skipping unbackfilled history.
	trimCount := len(seqs) - (maxSessionAppliedSeqWindow / 2)
	if trimCount <= 0 {
		return
	}

	liveStart := ps.sessionLiveStartSeq[sid]
	if ps.sessionBackfilled[sid] || liveStart == 0 {
		newFloor := ps.sessionAppliedFloor[sid]
		for _, seq := range seqs[:trimCount] {
			delete(applied, seq)
			if seq > newFloor {
				newFloor = seq
			}
		}
		if newFloor > 0 {
			ps.sessionAppliedFloor[sid] = newFloor
		}
		return
	}

	splitIdx := sort.Search(len(seqs), func(i int) bool { return seqs[i] >= liveStart })
	preLive := seqs[:splitIdx]
	live := seqs[splitIdx:]

	// First compact the live suffix into sessionLiveAppliedRange[sid] (keeping recent live seqs).
	keepLive := maxSessionAppliedSeqWindow / 4
	evictLive := 0
	if len(live) > keepLive {
		evictLive = min(trimCount, len(live)-keepLive)
	}
	if evictLive > 0 {
		lr := ps.sessionLiveAppliedRange[sid]
		for _, seq := range live[:evictLive] {
			delete(applied, seq)
			if lr.lo == 0 || seq < lr.lo {
				lr.lo = seq
			}
			if seq > lr.hi {
				lr.hi = seq
			}
		}
		ps.sessionLiveAppliedRange[sid] = lr
		trimCount -= evictLive
	}

	// Next compact already-replayed historical pre-live seqs (< liveStart) into sessionAppliedFloor.
	if trimCount > 0 && len(preLive) > 0 {
		evictPre := min(trimCount, len(preLive))
		newFloor := ps.sessionAppliedFloor[sid]
		for _, seq := range preLive[:evictPre] {
			delete(applied, seq)
			if seq > newFloor {
				newFloor = seq
			}
		}
		if newFloor > 0 {
			ps.sessionAppliedFloor[sid] = newFloor
		}
		trimCount -= evictPre
	}

	// Fallback if preLive was empty and live still exceeded window.
	if trimCount > 0 && evictLive < len(live) {
		remLive := live[evictLive:]
		evictMore := min(trimCount, len(remLive))
		lr := ps.sessionLiveAppliedRange[sid]
		for _, seq := range remLive[:evictMore] {
			delete(applied, seq)
			if lr.lo == 0 || seq < lr.lo {
				lr.lo = seq
			}
			if seq > lr.hi {
				lr.hi = seq
			}
		}
		ps.sessionLiveAppliedRange[sid] = lr
	}
}

func (ps *projectionStore) evictSessionProjection(sessionID string) {
	targetID := strings.TrimSpace(sessionID)
	if targetID == "" {
		return
	}
	delete(ps.sessions, targetID)
	delete(ps.timelines, targetID)
	if d, ok := ps.diffs[targetID]; ok && (d.WorktreeID == "" || d.WorktreeID != targetID) {
		delete(ps.diffs, targetID)
	}
	delete(ps.plans, targetID)
	delete(ps.approvals, targetID)
	delete(ps.approvalHosts, targetID)
	delete(ps.sessionCommands, targetID)
	delete(ps.sessionLastProjectedSeq, targetID)
	delete(ps.sessionLatestStatus, targetID)
	delete(ps.sessionStatusSeq, targetID)
	delete(ps.sessionLastTurnHarnessSeq, targetID)
	delete(ps.sessionSyntheticPlaceholder, targetID)
	delete(ps.sessionAppliedSeqs, targetID)
	delete(ps.sessionAppliedFloor, targetID)
	delete(ps.sessionLiveStartSeq, targetID)
	delete(ps.sessionLiveAppliedRange, targetID)
	delete(ps.sessionFirstSeq, targetID)
	delete(ps.sessionBackfilled, targetID)
	delete(ps.sessionBackfillCursor, targetID)
	delete(ps.sessionSawCreate, targetID)
	delete(ps.sessionMissingHistory, targetID)
	delete(ps.sessionResolvedApprovals, targetID)
	delete(ps.sessionApprovalsClearedSeq, targetID)
	delete(ps.sessionAuthoritativeApprovalsSeq, targetID)
	delete(ps.sessionLastErrorSeq, targetID)
	delete(ps.sessionErrorClearedSeq, targetID)
	delete(ps.sessionPlanSeq, targetID)
	delete(ps.sessionDiffSeq, targetID)
	delete(ps.sessionQueueState, targetID)
	delete(ps.workLogProgress, targetID)
	delete(ps.workLogMaxSeq, targetID)
	delete(ps.sessionRev, targetID)
	delete(ps.activityRev, targetID)
	delete(ps.deltaBufs, targetID)
	delete(ps.dirtyDeltaSessions, targetID)
	for msgID, rec := range ps.optimistic {
		if rec == nil || strings.TrimSpace(rec.msg.SessionID) == targetID {
			delete(ps.optimistic, msgID)
		}
	}
	ps.removeArchivedTimelineTracking(targetID)
	ps.removeHydratedTimelineTracking(targetID)
	ps.activityCacheMu.Lock()
	delete(ps.activityCache, targetID)
	ps.activityCacheMu.Unlock()
	ps.cleanupSessionTurnTrackers(targetID)
	ps.cleanupSessionPeerState(targetID)
}

func (ps *projectionStore) removeArchivedTimelineTracking(sessionID string) {
	sid := strings.TrimSpace(sessionID)
	if sid == "" {
		return
	}
	delete(ps.archivedTimelineHosts, sid)
	if idx := slices.Index(ps.archivedTimelineOrder, sid); idx >= 0 {
		ps.archivedTimelineOrder = slices.Delete(ps.archivedTimelineOrder, idx, idx+1)
	}
}

func (ps *projectionStore) recordArchivedTimelineAccess(sessionID, hostID string) {
	sid := strings.TrimSpace(sessionID)
	if sid == "" {
		return
	}
	if _, active := ps.sessions[sid]; active {
		ps.removeArchivedTimelineTracking(sid)
		return
	}
	if idx := slices.Index(ps.archivedTimelineOrder, sid); idx >= 0 {
		ps.archivedTimelineOrder = slices.Delete(ps.archivedTimelineOrder, idx, idx+1)
	}
	ps.archivedTimelineOrder = append(ps.archivedTimelineOrder, sid)
	if hid := strings.TrimSpace(hostID); hid != "" {
		if ps.archivedTimelineHosts == nil {
			ps.archivedTimelineHosts = make(map[string]string)
		}
		ps.archivedTimelineHosts[sid] = hid
	}
	for len(ps.archivedTimelineOrder) > maxArchivedTimelines {
		oldest := ps.archivedTimelineOrder[0]
		ps.archivedTimelineOrder = ps.archivedTimelineOrder[1:]
		delete(ps.archivedTimelineHosts, oldest)
		if _, active := ps.sessions[oldest]; !active {
			ps.evictSessionProjection(oldest)
		}
	}
}

func (ps *projectionStore) removeHydratedTimelineTracking(sessionID string) {
	sid := strings.TrimSpace(sessionID)
	if sid == "" {
		return
	}
	if idx := slices.Index(ps.hydratedTimelineOrder, sid); idx >= 0 {
		ps.hydratedTimelineOrder = slices.Delete(ps.hydratedTimelineOrder, idx, idx+1)
	}
}

func (ps *projectionStore) isTimelineProtectedFromEvictionLocked(sid string) bool {
	sess, ok := ps.sessions[sid]
	if !ok {
		return false
	}
	if sess.Status == protocol.SessionRunning || sess.Status == protocol.SessionWaitingApproval {
		return true
	}
	if sess.BackgroundSubagents > 0 || sess.BackgroundTools > 0 || len(sess.BackgroundActivities) > 0 {
		return true
	}
	return ps.isSessionEffectivelyRunningLocked(sid, sess, ps.timelines[sid])
}

func isTimelineHydratedBodyEmpty(tl *SessionTimeline) bool {
	return tl == nil || (len(tl.Messages) == 0 &&
		len(tl.Thoughts) == 0 &&
		len(tl.ToolCalls) == 0 &&
		len(tl.WorkLog) == 0 &&
		len(tl.Turns) == 0 &&
		tl.ActivitySummary == nil)
}

func (ps *projectionStore) evictIdleTimelineBodyLocked(sid string) bool {
	tl := ps.timelines[sid]
	if tl == nil {
		ps.removeHydratedTimelineTracking(sid)
		return false
	}
	hadBody := !isTimelineHydratedBodyEmpty(tl)
	// Clear heavy timeline body while keeping Optimistic and QueuedTurns intact
	// so sidebar metadata and pending local submits survive until re-hydration.
	tl.Messages = nil
	tl.Thoughts = nil
	tl.ToolCalls = nil
	tl.WorkLog = nil
	tl.ActivitySummary = nil
	tl.Turns = nil
	tl.TimelineIncomplete = true

	// Reset backfill/dedup state so reopening this session cleanly replays from seq 0.
	delete(ps.sessionBackfilled, sid)
	delete(ps.sessionBackfillCursor, sid)
	delete(ps.sessionLastProjectedSeq, sid)
	delete(ps.sessionAppliedSeqs, sid)
	delete(ps.sessionAppliedFloor, sid)
	delete(ps.sessionLiveStartSeq, sid)
	delete(ps.sessionLiveAppliedRange, sid)
	delete(ps.sessionFirstSeq, sid)
	delete(ps.sessionSawCreate, sid)
	ps.sessionMissingHistory[sid] = true
	delete(ps.deltaBufs, sid)
	delete(ps.dirtyDeltaSessions, sid)

	ps.activityCacheMu.Lock()
	delete(ps.activityCache, sid)
	ps.activityCacheMu.Unlock()
	ps.removeHydratedTimelineTracking(sid)
	ps.bumpActivityRev(sid)
	return hadBody
}

func (ps *projectionStore) evictExcessIdleTimelinesLocked(maxIdle int) {
	if maxIdle < 0 {
		maxIdle = 0
	}
	if len(ps.hydratedTimelineOrder) == 0 {
		return
	}
	kept := make([]string, 0, len(ps.hydratedTimelineOrder))
	var toEvict []string
	keptIdle := 0
	for i := len(ps.hydratedTimelineOrder) - 1; i >= 0; i-- {
		sid := ps.hydratedTimelineOrder[i]
		sess, active := ps.sessions[sid]
		if !active || sess.Archived {
			continue
		}
		tl := ps.timelines[sid]
		if tl == nil {
			continue
		}
		if ps.isTimelineProtectedFromEvictionLocked(sid) {
			kept = append(kept, sid)
			continue
		}
		if isTimelineHydratedBodyEmpty(tl) {
			continue
		}
		if keptIdle < maxIdle {
			keptIdle++
			kept = append(kept, sid)
			continue
		}
		toEvict = append(toEvict, sid)
	}
	slices.Reverse(kept)
	ps.hydratedTimelineOrder = kept
	for _, sid := range toEvict {
		ps.evictIdleTimelineBodyLocked(sid)
	}
}

func (ps *projectionStore) recordHydratedTimelineAccess(sessionID string) {
	sid := strings.TrimSpace(sessionID)
	if sid == "" {
		return
	}
	sess, active := ps.sessions[sid]
	if !active || sess.Archived {
		ps.removeHydratedTimelineTracking(sid)
		return
	}
	tl := ps.timelines[sid]
	if tl == nil || isTimelineHydratedBodyEmpty(tl) {
		return
	}
	if n := len(ps.hydratedTimelineOrder); n == 0 || ps.hydratedTimelineOrder[n-1] != sid {
		if idx := slices.Index(ps.hydratedTimelineOrder, sid); idx >= 0 {
			ps.hydratedTimelineOrder = slices.Delete(ps.hydratedTimelineOrder, idx, idx+1)
		}
		ps.hydratedTimelineOrder = append(ps.hydratedTimelineOrder, sid)
	}
	if ps.mobileClient && ps.batchDepth == 0 {
		ps.evictExcessIdleTimelinesLocked(mobileMaxHydratedIdleTimelines)
	}
}

func (ps *projectionStore) trimMobileMemoryLocked() {
	var archivedOnly []string
	for sid := range ps.timelines {
		if _, active := ps.sessions[sid]; !active {
			archivedOnly = append(archivedOnly, sid)
		}
	}
	for _, sid := range archivedOnly {
		ps.evictSessionProjection(sid)
	}
	ps.archivedTimelineOrder = nil
	clear(ps.archivedTimelineHosts)

	// Ensure any active hydrated timeline created outside explicit LRU recording
	// (e.g., seeded directly in tests or before tracking) is considered oldest.
	inOrder := make(map[string]struct{}, len(ps.hydratedTimelineOrder))
	for _, sid := range ps.hydratedTimelineOrder {
		inOrder[sid] = struct{}{}
	}
	var untracked []string
	for sid, tl := range ps.timelines {
		if _, active := ps.sessions[sid]; !active || tl == nil || isTimelineHydratedBodyEmpty(tl) {
			continue
		}
		if _, ok := inOrder[sid]; !ok {
			untracked = append(untracked, sid)
		}
	}
	if len(untracked) > 0 {
		sort.Strings(untracked)
		ps.hydratedTimelineOrder = append(untracked, ps.hydratedTimelineOrder...)
	}
	ps.evictExcessIdleTimelinesLocked(mobileTrimKeepIdleTimelines)

	ps.activityCacheMu.Lock()
	clear(ps.activityCache)
	ps.activityCacheMu.Unlock()

	for sid := range ps.deltaBufs {
		ps.flushSessionDeltaBufs(sid)
		if bufs := ps.deltaBufs[sid]; bufs != nil {
			if sess, active := ps.sessions[sid]; !active || sess.Status != protocol.SessionRunning {
				delete(ps.deltaBufs, sid)
				delete(ps.dirtyDeltaSessions, sid)
			}
		}
	}
}

func (ps *projectionStore) recordAuthoritativeStatus(sid string, seq uint64, status protocol.SessionStatus) {
	sid = strings.TrimSpace(sid)
	if sid == "" {
		return
	}
	delete(ps.sessionSyntheticPlaceholder, sid)
	if status == "" {
		return
	}
	if seq == 0 || seq >= ps.sessionStatusSeq[sid] {
		ps.sessionLatestStatus[sid] = status
		if seq > ps.sessionStatusSeq[sid] {
			ps.sessionStatusSeq[sid] = seq
		}
	}
}

func (ps *projectionStore) isHistoricalStatusEvent(sid string, evSeq uint64) bool {
	existing, hadExisting := ps.sessions[sid]
	if !hadExisting || evSeq == 0 || ps.sessionSyntheticPlaceholder[sid] {
		return false
	}
	authSeq := ps.sessionStatusSeq[sid]
	if existing.LastSeq > authSeq {
		authSeq = existing.LastSeq
	}
	return authSeq > 0 && evSeq <= authSeq
}

func (ps *projectionStore) upsertAuthoritativeSession(sess protocol.Session, forceStatus bool) {
	sess = cloneSession(sess)
	if sess.ID == "" {
		return
	}
	if sess.Archived {
		if _, hadActive := ps.sessions[sess.ID]; hadActive {
			ps.evictSessionProjection(sess.ID)
			return
		}
		delete(ps.sessions, sess.ID)
		delete(ps.sessionStatusSeq, sess.ID)
		delete(ps.sessionLatestStatus, sess.ID)
		delete(ps.sessionSyntheticPlaceholder, sess.ID)
		if tl, hasTL := ps.timelines[sess.ID]; hasTL && tl != nil {
			if sess.Status == protocol.SessionStopped || sess.Status == protocol.SessionIdle {
				tl.LastError = nil
				ps.clearTimelineStreamingForSession(sess.ID, tl)
			}
		}
		ps.bumpSessionRev(sess.ID)
		return
	}
	tl := ps.ensureTimeline(sess.ID)
	authLastSeq := sess.LastSeq

	hasNewerLiveStatus := !forceStatus &&
		ps.sessionStatusSeq[sess.ID] > sess.LastSeq &&
		ps.sessionLatestStatus[sess.ID] != ""

	existing, hadExisting := ps.sessions[sess.ID]
	wasPlaceholder := ps.sessionSyntheticPlaceholder[sess.ID]
	if (!hadExisting || wasPlaceholder) && !ps.sessionBackfilled[sess.ID] && !ps.sessionSawCreate[sess.ID] {
		if ps.sessionLastProjectedSeq[sess.ID] == 0 && authLastSeq > 0 {
			ps.sessionMissingHistory[sess.ID] = true
		} else if ps.sessionLastProjectedSeq[sess.ID] > 0 &&
			(ps.sessionFirstSeq[sess.ID].seq > 1 || ps.sessionLiveStartSeq[sess.ID] > 1) {
			ps.sessionMissingHistory[sess.ID] = true
		}
	}
	if hadExisting {
		if strings.TrimSpace(sess.Role) == "" && strings.TrimSpace(existing.Role) != "" {
			sess.Role = existing.Role
		}
		if sess.LastTurnHarness == "" && existing.LastTurnHarness != "" {
			sess.LastTurnHarness = existing.LastTurnHarness
		}
		sess.UsedHarnesses = MergeUsedHarnesses(sess.UsedHarnesses, existing.UsedHarnesses...)
		if (sess.LastCompletedAt == nil || sess.LastCompletedAt.IsZero()) && existing.LastCompletedAt != nil && !existing.LastCompletedAt.IsZero() {
			t := *existing.LastCompletedAt
			sess.LastCompletedAt = &t
		}
	}

	if hasNewerLiveStatus {
		delete(ps.sessionSyntheticPlaceholder, sess.ID)
		sess.Status = ps.sessionLatestStatus[sess.ID]
		if hadExisting {
			if existing.LastSeq > sess.LastSeq {
				sess.LastSeq = existing.LastSeq
			}
			if existing.LastTurnHarness != "" && ps.sessionLastTurnHarnessSeq[sess.ID] > authLastSeq {
				sess.LastTurnHarness = existing.LastTurnHarness
			}
			if existing.LastCompletedAt != nil && !existing.LastCompletedAt.IsZero() &&
				(sess.LastCompletedAt == nil || existing.LastCompletedAt.After(*sess.LastCompletedAt)) {
				t := *existing.LastCompletedAt
				sess.LastCompletedAt = &t
			}
			if existing.Ephemeral {
				sess.Ephemeral = true
			}
		}
		if maxProj := ps.sessionLastProjectedSeq[sess.ID]; maxProj > sess.LastSeq {
			sess.LastSeq = maxProj
		}
	} else {
		delete(ps.sessionSyntheticPlaceholder, sess.ID)
		if sess.Status != "" {
			ps.sessionLatestStatus[sess.ID] = sess.Status
			if sess.LastSeq > ps.sessionStatusSeq[sess.ID] {
				ps.sessionStatusSeq[sess.ID] = sess.LastSeq
			}
		}
		if sess.LastTurnHarness != "" && authLastSeq > ps.sessionLastTurnHarnessSeq[sess.ID] {
			ps.sessionLastTurnHarnessSeq[sess.ID] = authLastSeq
		}
		if sess.Status == protocol.SessionIdle && authLastSeq > 0 {
			ps.clearTimelineStreamingUpToSeq(sess.ID, tl, authLastSeq)
		} else if sess.Status == protocol.SessionStopped {
			ps.clearTimelineStreamingUpToSeq(sess.ID, tl, 0)
		}
		if maxProj := ps.sessionLastProjectedSeq[sess.ID]; maxProj > sess.LastSeq {
			sess.LastSeq = maxProj
		}
	}
	if !ps.projectIsGitLocked(sess.ProjectID) {
		sess.Additions = 0
		sess.Deletions = 0
		if sess.SourceContext != nil {
			sess.SourceContext.Branch = ""
			sess.SourceContext.HeadSHA = ""
		}
	}
	ps.sessions[sess.ID] = sess
	ps.removeArchivedTimelineTracking(sess.ID)
	ps.bumpSessionRev(sess.ID)
	ps.recordChildHarnessOnParent(sess)
}

func (ps *projectionStore) recordChildHarnessOnParent(child protocol.Session) {
	parentID := strings.TrimSpace(child.ParentSessionID)
	if parentID == "" || parentID == child.ID {
		return
	}
	childHarness := CanonicalHarnessKind(EffectiveLastTurnHarness(child))
	if childHarness == "" {
		return
	}
	parent, ok := ps.sessions[parentID]
	if !ok {
		return
	}
	merged := MergeUsedHarnesses(parent.UsedHarnesses, childHarness)
	if slices.Equal(merged, parent.UsedHarnesses) {
		return
	}
	parent.UsedHarnesses = merged
	ps.sessions[parentID] = parent
	ps.bumpSessionRev(parentID)
}

func finalizeTimelineOpenTools(tl *SessionTimeline, matchTurnID string, excludeTurnID string, terminalStatus string) bool {
	return finalizeTimelineOpenToolsBeforeSeq(tl, matchTurnID, excludeTurnID, terminalStatus, 0)
}

func finalizeTimelineOpenToolsBeforeSeq(tl *SessionTimeline, matchTurnID string, excludeTurnID string, terminalStatus string, maxSeq uint64) bool {
	if tl == nil {
		return false
	}
	if terminalStatus == "" {
		terminalStatus = "failed"
	}
	changed := false
	for i := range tl.ToolCalls {
		tc := &tl.ToolCalls[i]
		if !IsToolCallActive(tc.Status) {
			continue
		}
		if maxSeq > 0 && tc.Seq > 0 && tc.Seq >= maxSeq {
			continue
		}
		if matchTurnID != "" && tc.TurnID != matchTurnID {
			continue
		}
		if excludeTurnID != "" && tc.TurnID == excludeTurnID {
			continue
		}
		tc.Status = terminalStatus
		changed = true
	}
	for i := range tl.WorkLog {
		wl := &tl.WorkLog[i]
		if !IsToolCallActive(wl.Status) {
			continue
		}
		if maxSeq > 0 && wl.Seq > 0 && wl.Seq >= maxSeq {
			continue
		}
		// Never prematurely close cross-harness spawned child subagent worklogs;
		// their lifecycle is tracked authoritatively via the child session.
		if wl.Subagent != nil && strings.TrimSpace(wl.Subagent.ChildSessionID) != "" {
			continue
		}
		if matchTurnID != "" && wl.TurnID != matchTurnID {
			continue
		}
		if excludeTurnID != "" && wl.TurnID == excludeTurnID {
			continue
		}
		wl.Status = terminalStatus
		changed = true
	}
	return changed
}

func clearTimelineStreaming(tl *SessionTimeline) {
	if tl == nil {
		return
	}
	for i := range tl.Messages {
		if tl.Messages[i].Streaming {
			tl.Messages[i].Streaming = false
		}
	}
	for i := range tl.Thoughts {
		if !tl.Thoughts[i].Completed {
			tl.Thoughts[i].Completed = true
		}
	}
}

func (ps *projectionStore) clearTimelineStreamingForSession(sid string, tl *SessionTimeline) {
	if tl == nil {
		return
	}
	ps.finalizeAllSessionDeltaBufs(sid, tl)
	clearTimelineStreaming(tl)
	ps.bumpSessionRev(sid)
}

func (ps *projectionStore) clearTimelineStreamingUpToSeq(sid string, tl *SessionTimeline, maxSeq uint64) {
	if tl == nil {
		return
	}
	changed := false
	for i := range tl.Messages {
		if tl.Messages[i].Streaming && (maxSeq == 0 || tl.Messages[i].Seq == 0 || tl.Messages[i].Seq <= maxSeq) {
			ps.finalizeMessageDeltaBuf(sid, tl, i)
			tl.Messages[i].Streaming = false
			changed = true
		}
	}
	for i := range tl.Thoughts {
		if !tl.Thoughts[i].Completed && (maxSeq == 0 || tl.Thoughts[i].Seq == 0 || tl.Thoughts[i].Seq <= maxSeq) {
			ps.finalizeThoughtDeltaBuf(sid, tl, i)
			tl.Thoughts[i].Completed = true
			changed = true
		}
	}
	if changed {
		ps.bumpSessionRev(sid)
	}
}

func (ps *projectionStore) isSessionTimelineIncompleteLocked(sessionID string) bool {
	sid := strings.TrimSpace(sessionID)
	if sid == "" {
		return false
	}
	sess, ok := ps.sessions[sid]
	if !ok {
		return false
	}
	if !ps.sessionBackfilled[sid] && ps.sessionMissingHistory[sid] {
		return true
	}
	if !ps.sessionBackfilled[sid] && ps.sessionBackfillCursor[sid] > 0 {
		// Paginated backfill started (e.g. Page 1 applied) and aborted before !HasMore.
		return true
	}
	projectedWatermark := max(ps.sessionLastProjectedSeq[sid], ps.sessionBackfillCursor[sid])
	if sess.LastSeq > projectedWatermark {
		return true
	}
	if !ps.sessionBackfilled[sid] && !ps.sessionSawCreate[sid] && sess.LastSeq > 0 {
		tl := ps.timelines[sid]
		hasTranscript := tl != nil &&
			(len(tl.Messages) > 0 || len(tl.Thoughts) > 0 || len(tl.ToolCalls) > 0 || len(tl.WorkLog) > 0)
		if !hasTranscript {
			return true
		}
	}
	return false
}

func (ps *projectionStore) isSessionEffectivelyRunningLocked(sid string, sess protocol.Session, tl *SessionTimeline) bool {
	if sess.Archived {
		return false
	}
	switch sess.Status {
	case protocol.SessionWaitingApproval, protocol.SessionError, protocol.SessionStopped:
		return false
	case protocol.SessionRunning:
		return true
	}
	if tl == nil || ps.isSessionTimelineIncompleteLocked(sid) {
		return false
	}
	authNonRunningSeq := uint64(0)
	if st := ps.sessionLatestStatus[sid]; st != "" && st != protocol.SessionRunning {
		authNonRunningSeq = ps.sessionStatusSeq[sid]
	}
	for i := len(tl.Messages) - 1; i >= 0; i-- {
		if !tl.Messages[i].Streaming {
			continue
		}
		itemSeq := tl.Messages[i].Seq
		if itemSeq > 0 && authNonRunningSeq > 0 && itemSeq <= authNonRunningSeq {
			continue
		}
		return true
	}
	for i := len(tl.Thoughts) - 1; i >= 0; i-- {
		if tl.Thoughts[i].Completed {
			continue
		}
		itemSeq := tl.Thoughts[i].Seq
		if itemSeq > 0 && authNonRunningSeq > 0 && itemSeq <= authNonRunningSeq {
			continue
		}
		return true
	}
	return false
}

func (ps *projectionStore) applyProjectedTimelineStateLocked(sid string, cp *SessionTimeline) {
	if cp == nil {
		return
	}
	incomplete := ps.isSessionTimelineIncompleteLocked(sid)
	cp.TimelineIncomplete = incomplete
	sess, ok := ps.sessions[sid]
	if !ok || sess.Status == protocol.SessionRunning {
		return
	}
	authNonRunningSeq := uint64(0)
	if st := ps.sessionLatestStatus[sid]; st != "" && st != protocol.SessionRunning {
		authNonRunningSeq = ps.sessionStatusSeq[sid]
	}
	if !incomplete && authNonRunningSeq == 0 {
		return
	}
	isStale := func(itemSeq uint64) bool {
		if incomplete {
			return true
		}
		if itemSeq == 0 {
			return false
		}
		return authNonRunningSeq > 0 && itemSeq <= authNonRunningSeq
	}
	for i := range cp.Messages {
		if cp.Messages[i].Streaming && isStale(cp.Messages[i].Seq) {
			cp.Messages[i].Streaming = false
		}
	}
	for i := range cp.Thoughts {
		if !cp.Thoughts[i].Completed && isStale(cp.Thoughts[i].Seq) {
			cp.Thoughts[i].Completed = true
		}
	}
}

func (ps *projectionStore) needsSessionTimelineBackfill(sessionID string) bool {
	sid := strings.TrimSpace(sessionID)
	if sid == "" {
		return false
	}
	sess, ok := ps.sessions[sid]
	if !ok {
		return false
	}
	if !ps.sessionBackfilled[sid] && ps.sessionMissingHistory[sid] {
		return true
	}
	if !ps.sessionBackfilled[sid] && ps.sessionBackfillCursor[sid] > 0 {
		// Backfill previously started (e.g. Page 1 applied) and aborted before reaching !HasMore.
		return true
	}
	projectedWatermark := max(ps.sessionLastProjectedSeq[sid], ps.sessionBackfillCursor[sid])
	if sess.LastSeq > projectedWatermark {
		return true
	}
	if ps.sessionBackfilled[sid] {
		return false
	}
	tl := ps.timelines[sid]
	hasTranscript := tl != nil &&
		(len(tl.Messages) > 0 || len(tl.Thoughts) > 0 || len(tl.ToolCalls) > 0 || len(tl.WorkLog) > 0)
	return !hasTranscript || !ps.sessionSawCreate[sid]
}

func (ps *projectionStore) applySessionHistoryEvents(
	hostID, sessionID string,
	events []protocol.EventEnvelope,
) bool {
	changed, needsSort := ps.applySessionHistoryEventsCore(hostID, sessionID, events, false, false)
	_ = needsSort
	return changed
}

func (ps *projectionStore) sortSessionTimelineBySeq(sessionID string) {
	sid := strings.TrimSpace(sessionID)
	if sid == "" {
		return
	}
	tl, ok := ps.timelines[sid]
	if !ok || tl == nil {
		return
	}
	ps.flushSessionDeltaBufs(sid)
	seqOrderKey := func(seq uint64) uint64 {
		if seq == 0 {
			return ^uint64(0)
		}
		return seq
	}
	if len(tl.Messages) > 1 {
		sort.SliceStable(tl.Messages, func(i, j int) bool {
			return seqOrderKey(tl.Messages[i].Seq) < seqOrderKey(tl.Messages[j].Seq)
		})
	}
	if len(tl.Thoughts) > 1 {
		sort.SliceStable(tl.Thoughts, func(i, j int) bool {
			return seqOrderKey(tl.Thoughts[i].Seq) < seqOrderKey(tl.Thoughts[j].Seq)
		})
	}
	if len(tl.ToolCalls) > 1 {
		sort.SliceStable(tl.ToolCalls, func(i, j int) bool {
			return seqOrderKey(tl.ToolCalls[i].Seq) < seqOrderKey(tl.ToolCalls[j].Seq)
		})
		ps.bumpActivityRev(sid)
	}
	if len(tl.WorkLog) > 1 {
		toolSeqByTurnID := make(map[string]uint64, len(tl.ToolCalls))
		toolSeqByID := make(map[string]uint64, len(tl.ToolCalls))
		turnEarliestSeq := make(map[string]uint64)
		recordTurnSeq := func(turnID string, seq uint64) {
			tid := strings.TrimSpace(turnID)
			if tid == "" || seq == 0 {
				return
			}
			if prev, exists := turnEarliestSeq[tid]; !exists || seq < prev {
				turnEarliestSeq[tid] = seq
			}
		}
		for i := range tl.Messages {
			recordTurnSeq(tl.Messages[i].TurnID, tl.Messages[i].Seq)
		}
		for i := range tl.Thoughts {
			recordTurnSeq(tl.Thoughts[i].TurnID, tl.Thoughts[i].Seq)
		}
		for i := range tl.ToolCalls {
			tc := &tl.ToolCalls[i]
			if id := strings.TrimSpace(tc.ToolCallID); id != "" && tc.Seq > 0 {
				if tid := strings.TrimSpace(tc.TurnID); tid != "" {
					k := tid + "\x00" + id
					if prev, exists := toolSeqByTurnID[k]; !exists || tc.Seq < prev {
						toolSeqByTurnID[k] = tc.Seq
					}
				}
				if prev, exists := toolSeqByID[id]; !exists || tc.Seq < prev {
					toolSeqByID[id] = tc.Seq
				}
			}
			recordTurnSeq(tc.TurnID, tc.Seq)
		}
		for i := range tl.WorkLog {
			recordTurnSeq(tl.WorkLog[i].TurnID, tl.WorkLog[i].Seq)
		}
		workLogOrderKey := func(w protocol.WorkLogPayload) uint64 {
			if w.Seq > 0 {
				return w.Seq
			}
			tid := strings.TrimSpace(w.TurnID)
			if id := strings.TrimSpace(w.EntryID); id != "" {
				if tid != "" {
					if seq := toolSeqByTurnID[tid+"\x00"+id]; seq > 0 {
						return seq
					}
				}
				if seq := toolSeqByID[id]; seq > 0 {
					return seq
				}
			}
			if tid != "" {
				if seq := turnEarliestSeq[tid]; seq > 0 {
					return seq
				}
			}
			return ^uint64(0)
		}
		sort.SliceStable(tl.WorkLog, func(i, j int) bool {
			return workLogOrderKey(tl.WorkLog[i]) < workLogOrderKey(tl.WorkLog[j])
		})
		ps.bumpActivityRev(sid)
	}
	ps.bumpSessionRev(sid)
}

func (ps *projectionStore) applySessionHistoryEventsCore(
	hostID, sessionID string,
	events []protocol.EventEnvelope,
	deferSort bool,
	archivedHistoryOnly bool,
) (changed bool, insertedOlder bool) {
	sid := strings.TrimSpace(sessionID)
	if sid == "" || len(events) == 0 {
		return false, false
	}
	sorted := sortEventsBySeq(events)
	prevMaxSeq := ps.sessionLastProjectedSeq[sid]
	prevSess, hadPrevSess := ps.sessions[sid]
	prevWasPlaceholder := ps.sessionSyntheticPlaceholder[sid]
	authoritativeSeq := prevSess.LastSeq
	sawNewerThanAuthoritative := false

	ps.beginEventBatch()
	for _, ev := range sorted {
		evSID := strings.TrimSpace(ev.SessionID)
		if evSID == "" {
			ev.SessionID = sid
			evSID = sid
		} else if evSID != sid {
			continue
		}
		var fp uint64
		if ev.Seq > 0 {
			fp = eventEnvelopeFingerprint(ev)
			if ps.isDuplicateSessionEventFP(evSID, ev.Seq, fp) {
				continue
			}
		}
		if prevMaxSeq > 0 && ev.Seq > 0 && ev.Seq < prevMaxSeq {
			insertedOlder = true
		}
		if hadPrevSess && !prevWasPlaceholder && authoritativeSeq > 0 && ev.Seq > authoritativeSeq {
			sawNewerThanAuthoritative = true
		}
		ps.applyEventWithFPAndMode(hostID, ev, fp, true, true)
		changed = true
	}
	ps.endEventBatch()

	if archivedHistoryOnly {
		delete(ps.sessions, sid)
		delete(ps.sessionStatusSeq, sid)
		delete(ps.sessionLatestStatus, sid)
		delete(ps.sessionSyntheticPlaceholder, sid)
		ps.ensureTimeline(sid)
		ps.bumpSessionRev(sid)
		if insertedOlder && !deferSort {
			ps.sortSessionTimelineBySeq(sid)
		}
		return changed, insertedOlder
	}

	if hadPrevSess && !prevWasPlaceholder && authoritativeSeq > 0 && !sawNewerThanAuthoritative {
		if curSess, ok := ps.sessions[sid]; ok {
			curSess.Unread = prevSess.Unread
			curSess.Muted = prevSess.Muted
			curSess.Pinned = prevSess.Pinned
			if prevSess.LastTurnHarness != "" {
				curSess.LastTurnHarness = prevSess.LastTurnHarness
			}
			curSess.UsedHarnesses = MergeUsedHarnesses(prevSess.UsedHarnesses, curSess.UsedHarnesses...)
			if prevSess.LastCompletedAt != nil && !prevSess.LastCompletedAt.IsZero() &&
				(curSess.LastCompletedAt == nil || prevSess.LastCompletedAt.After(*curSess.LastCompletedAt)) {
				t := *prevSess.LastCompletedAt
				curSess.LastCompletedAt = &t
			}
			if prevSess.LastSeq > curSess.LastSeq {
				curSess.LastSeq = prevSess.LastSeq
			}
			ps.sessions[sid] = curSess
			ps.bumpSessionRev(sid)
		}
	} else if hadPrevSess && prevWasPlaceholder {
		if curSess, ok := ps.sessions[sid]; ok && prevMaxSeq > curSess.LastSeq {
			curSess.LastSeq = prevMaxSeq
			ps.sessions[sid] = curSess
			ps.bumpSessionRev(sid)
		}
	}

	if insertedOlder {
		if !deferSort {
			ps.sortSessionTimelineBySeq(sid)
		}
		if hadPrevSess && ps.sessionLastProjectedSeq[sid] == prevMaxSeq {
			if curSess, ok := ps.sessions[sid]; ok {
				if latest := ps.sessionLatestStatus[sid]; latest != "" {
					curSess.Status = latest
				} else if ps.sessionStatusSeq[sid] == 0 && !prevWasPlaceholder && !ps.sessionSyntheticPlaceholder[sid] {
					curSess.Status = prevSess.Status
				}
				ps.sessions[sid] = curSess
				ps.bumpSessionRev(sid)
			}
		}
	}
	return changed, insertedOlder
}

// applyEvent projects one of the canonical protocol.EventType envelopes into ps.
func (ps *projectionStore) applyEvent(hostID string, ev protocol.EventEnvelope) {
	ps.applyEventWithFPAndMode(hostID, ev, 0, false, false)
}

func (ps *projectionStore) applyEventWithFP(hostID string, ev protocol.EventEnvelope, precomputedFP uint64, preserveTimelineOnArchive bool) {
	ps.applyEventWithFPAndMode(hostID, ev, precomputedFP, preserveTimelineOnArchive, false)
}

func (ps *projectionStore) applyEventWithFPAndMode(hostID string, ev protocol.EventEnvelope, precomputedFP uint64, preserveTimelineOnArchive bool, isBackfill bool) {
	sid := strings.TrimSpace(ev.SessionID)
	isCreate := ev.Type == protocol.EventSessionCreated
	if sid != "" && ev.Seq > 0 {
		fp := precomputedFP
		if fp == 0 {
			fp = eventEnvelopeFingerprint(ev)
		}
		if ps.checkAndRecordSessionSeqFPWithContext(sid, ev.Seq, fp, isBackfill, isCreate) {
			return
		}
	}
	if isCreate && sid != "" {
		ps.sessionSawCreate[sid] = true
		delete(ps.sessionMissingHistory, sid)
	}

	switch ev.Type {
	case protocol.EventSessionCreated, protocol.EventSessionUpdated:
		var sess protocol.Session
		if decodeSingleOrWrapped(ev.Payload, "session", &sess) == nil && sess.ID != "" {
			if sid == "" && ev.Seq > 0 {
				fp := precomputedFP
				if fp == 0 {
					fp = eventEnvelopeFingerprint(ev)
				}
				if ps.checkAndRecordSessionSeqFPWithContext(sess.ID, ev.Seq, fp, isBackfill, isCreate) {
					return
				}
			}
			if isCreate {
				ps.sessionSawCreate[sess.ID] = true
				delete(ps.sessionMissingHistory, sess.ID)
			}
			updatedStatus := sess.Status
			existing, hadExisting := ps.sessions[sess.ID]
			isHistoricalBackfill := ps.isHistoricalStatusEvent(sess.ID, ev.Seq)
			if isHistoricalBackfill {
				// Backfilling an older EventSessionCreated/EventSessionUpdated behind an
				// already-projected or session.list-hydrated session: fill missing identity
				// fields without clobbering newer status, title, unread/muted prefs, or LastSeq.
				sess = mergeSessionUpdate(sess, existing)
			} else if ev.Type == protocol.EventSessionUpdated && hadExisting {
				sess = mergeSessionUpdate(existing, sess)
			}
			if trimmedHostID := strings.TrimSpace(hostID); trimmedHostID != "" {
				sess.HostID = trimmedHostID
			}
			if ev.Seq > sess.LastSeq {
				sess.LastSeq = ev.Seq
			}
			if sess.Archived && !isHistoricalBackfill {
				_, hasInspectedTimeline := ps.timelines[sess.ID]
				if preserveTimelineOnArchive || (!hadExisting && hasInspectedTimeline) {
					delete(ps.sessions, sess.ID)
					delete(ps.sessionStatusSeq, sess.ID)
					delete(ps.sessionLatestStatus, sess.ID)
					delete(ps.sessionSyntheticPlaceholder, sess.ID)
					ps.cleanupSessionTurnTrackers(sess.ID)
					tl := ps.ensureTimeline(sess.ID)
					if updatedStatus == protocol.SessionStopped || updatedStatus == protocol.SessionIdle {
						tl.LastError = nil
						ps.clearTimelineStreamingForSession(sess.ID, tl)
					}
					ps.recordArchivedTimelineAccess(sess.ID, hostID)
					ps.bumpSessionRev(sess.ID)
					break
				}
				ps.evictSessionProjection(sess.ID)
				break
			}
			wasPlaceholder := ps.sessionSyntheticPlaceholder[sess.ID]
			if ev.Type == protocol.EventSessionUpdated && !isHistoricalBackfill && (!hadExisting || wasPlaceholder) && !ps.sessionBackfilled[sess.ID] && !ps.sessionSawCreate[sess.ID] {
				ps.sessionMissingHistory[sess.ID] = true
			}
			ps.sessions[sess.ID] = cloneSession(sess)
			ps.removeArchivedTimelineTracking(sess.ID)
			ps.bumpSessionRev(sess.ID)
			ps.recordChildHarnessOnParent(sess)
			if !isHistoricalBackfill {
				delete(ps.sessionSyntheticPlaceholder, sess.ID)
				if sess.Status != "" {
					ps.recordAuthoritativeStatus(sess.ID, ev.Seq, sess.Status)
				}
				if sess.LastTurnHarness != "" && ev.Seq > ps.sessionLastTurnHarnessSeq[sess.ID] {
					ps.sessionLastTurnHarnessSeq[sess.ID] = ev.Seq
				}
			}
			tl := ps.ensureTimeline(sess.ID)
			if ev.Type == protocol.EventSessionUpdated && !isHistoricalBackfill {
				if updatedStatus == protocol.SessionStopped || updatedStatus == protocol.SessionIdle {
					ps.cleanupSessionTurnTrackers(sess.ID)
					if ev.Seq == 0 || ev.Seq >= ps.sessionLastErrorSeq[sess.ID] {
						tl.LastError = nil
						if ev.Seq > ps.sessionErrorClearedSeq[sess.ID] {
							ps.sessionErrorClearedSeq[sess.ID] = ev.Seq
						}
					}
				}
				if updatedStatus == protocol.SessionIdle {
					if len(ps.approvals[sess.ID]) > 0 && sess.UnreadApprovals == 0 {
						delete(ps.approvals, sess.ID)
						delete(ps.approvalHosts, sess.ID)
					}
					if sess.UnreadApprovals == 0 && ev.Seq > ps.sessionApprovalsClearedSeq[sess.ID] {
						ps.sessionApprovalsClearedSeq[sess.ID] = ev.Seq
					}
					ps.clearTimelineStreamingUpToSeq(sess.ID, tl, ev.Seq)
					if finalizeTimelineOpenToolsBeforeSeq(tl, "", "", "done", ev.Seq) {
						ps.bumpActivityRev(sess.ID)
						ps.bumpSessionRev(sess.ID)
					}
					ps.flushSessionDeltaBufs(sess.ID)
				}
				if updatedStatus == protocol.SessionStopped {
					delete(ps.approvals, sess.ID)
					delete(ps.approvalHosts, sess.ID)
					if ev.Seq > ps.sessionApprovalsClearedSeq[sess.ID] {
						ps.sessionApprovalsClearedSeq[sess.ID] = ev.Seq
					}
					cur := ps.sessions[sess.ID]
					cur.UnreadApprovals = 0
					ps.sessions[sess.ID] = cur
					ps.clearTimelineStreamingForSession(sess.ID, tl)
					if finalizeTimelineOpenToolsBeforeSeq(tl, "", "", "failed", ev.Seq) {
						ps.bumpActivityRev(sess.ID)
						ps.bumpSessionRev(sess.ID)
					}
				}
			}
		}

	case protocol.EventSessionDeleted:
		targetID := sid
		if targetID == "" {
			var p protocol.SessionDeletedPayload
			if json.Unmarshal(ev.Payload, &p) == nil {
				targetID = strings.TrimSpace(p.SessionID)
			}
		}
		if targetID != "" {
			ps.evictSessionProjection(targetID)
		}

	case protocol.EventTurnStarted:
		var p struct {
			protocol.TurnStartedPayload
			ClientMsgID string `json:"client_msg_id"`
		}
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return
		}
		turnID := p.TurnID
		if turnID == "" {
			turnID = ev.TurnID
		}
		if p.ClientMsgID != "" {
			ps.removeOptimistic(sid, p.ClientMsgID)
		}
		if sid != "" {
			tl := ps.ensureTimeline(sid)
			if ev.Seq == 0 || ev.Seq >= ps.sessionLastErrorSeq[sid] {
				tl.LastError = nil
				if ev.Seq > ps.sessionErrorClearedSeq[sid] {
					ps.sessionErrorClearedSeq[sid] = ev.Seq
				}
			}
			if finalizeTimelineOpenToolsBeforeSeq(tl, "", turnID, "done", ev.Seq) {
				ps.bumpActivityRev(sid)
			}
			msgID := fmt.Sprintf("turn-%s-%d", turnID, ev.Seq)
			tl.Messages = append(tl.Messages, TimelineMessage{
				ID:          msgID,
				Seq:         ev.Seq,
				TurnID:      turnID,
				Role:        protocol.RoleUser,
				Harness:     p.Harness,
				Content:     p.Prompt,
				Attachments: sanitizeProjectedAttachments(p.Attachments),
				ClientMsgID: p.ClientMsgID,
				Timestamp:   ev.Timestamp,
			})
			ps.recordTurnStarted(tl, sid, turnID, ev.Timestamp)
			if p.Harness != "" && (len(tl.ToolCalls) > 0 || len(tl.WorkLog) > 0) {
				ps.bumpActivityRev(sid)
			}
			isHistorical := ps.isHistoricalStatusEvent(sid, ev.Seq)
			ps.touchSession(sid, hostID, ev.Seq, ev.Timestamp, ev.Type, func(s *protocol.Session) {
				turnHarness := p.Harness
				if turnHarness == "" {
					turnHarness = s.Harness
				}
				if turnHarness != "" && (ev.Seq == 0 || ev.Seq >= ps.sessionLastTurnHarnessSeq[sid]) {
					s.LastTurnHarness = turnHarness
					if ev.Seq > ps.sessionLastTurnHarnessSeq[sid] {
						ps.sessionLastTurnHarnessSeq[sid] = ev.Seq
					}
				}
				if turnHarness != "" {
					s.UsedHarnesses = MergeUsedHarnesses(s.UsedHarnesses, turnHarness)
				}
				if !isHistorical {
					s.Status = protocol.SessionRunning
					s.Unread = false
				}
			})
			if !isHistorical {
				ps.recordAuthoritativeStatus(sid, ev.Seq, protocol.SessionRunning)
			}
		}

	case protocol.EventTurnSteered:
		var p struct {
			protocol.TurnSteeredPayload
			ClientMsgID string `json:"client_msg_id"`
		}
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return
		}
		turnID := p.TurnID
		if turnID == "" {
			turnID = ev.TurnID
		}
		if p.ClientMsgID != "" {
			ps.removeOptimistic(sid, p.ClientMsgID)
		}
		if sid != "" {
			tl := ps.ensureTimeline(sid)
			tl.Messages = append(tl.Messages, TimelineMessage{
				ID:          fmt.Sprintf("steer-%s-%d", turnID, ev.Seq),
				Seq:         ev.Seq,
				TurnID:      turnID,
				Role:        protocol.RoleUser,
				Content:     p.Instruction,
				Attachments: sanitizeProjectedAttachments(p.Attachments),
				Annotations: slices.Clone(p.Annotations),
				Steered:     true,
				ClientMsgID: p.ClientMsgID,
				Timestamp:   ev.Timestamp,
			})
			ps.touchSession(sid, hostID, ev.Seq, ev.Timestamp, ev.Type, nil)
		}

	case protocol.EventTurnQueued:
		var p protocol.TurnQueuedPayload
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return
		}
		targetSid := strings.TrimSpace(p.SessionID)
		if targetSid == "" {
			targetSid = sid
		}
		if p.ClientMsgID != "" {
			ps.removeOptimistic(targetSid, p.ClientMsgID)
		}
		queueID := strings.TrimSpace(p.QueueID)
		if targetSid == "" || queueID == "" {
			return
		}
		qStateByID := ps.sessionQueueState[targetSid]
		if qStateByID == nil {
			qStateByID = make(map[string]queueEntryState)
			ps.sessionQueueState[targetSid] = qStateByID
		}
		if prev, exists := qStateByID[queueID]; exists && ev.Seq > 0 && prev.seq > ev.Seq {
			// Stale historical queue event superseded by a later transition (e.g. already dispatched).
			ps.touchSession(targetSid, hostID, ev.Seq, ev.Timestamp, ev.Type, nil)
			return
		}
		tl := ps.ensureTimeline(targetSid)
		switch p.Action {
		case "queued":
			if ev.Seq > 0 {
				qStateByID[queueID] = queueEntryState{seq: ev.Seq, removed: false}
			}
			item := QueuedTurn{
				QueueID:     p.QueueID,
				SessionID:   targetSid,
				Prompt:      p.Prompt,
				Attachments: sanitizeProjectedAttachments(p.Attachments),
				Interrupt:   p.Interrupt,
				CreatedAt:   ev.Timestamp,
			}
			idx := slices.IndexFunc(tl.QueuedTurns, func(q QueuedTurn) bool {
				return q.QueueID == p.QueueID
			})
			if p.Interrupt && p.Position == 1 && len(tl.QueuedTurns) > 0 {
				if idx >= 0 {
					tl.QueuedTurns = slices.Delete(tl.QueuedTurns, idx, idx+1)
				}
				tl.QueuedTurns = append([]QueuedTurn{item}, tl.QueuedTurns...)
			} else if idx >= 0 {
				tl.QueuedTurns[idx] = item
			} else {
				tl.QueuedTurns = append(tl.QueuedTurns, item)
			}
		case "dequeued", "promoted", "dispatched":
			if ev.Seq > 0 {
				qStateByID[queueID] = queueEntryState{seq: ev.Seq, removed: true}
			} else {
				qStateByID[queueID] = queueEntryState{seq: 1, removed: true}
			}
			idx := slices.IndexFunc(tl.QueuedTurns, func(q QueuedTurn) bool {
				return q.QueueID == p.QueueID
			})
			if idx >= 0 {
				tl.QueuedTurns = slices.Delete(tl.QueuedTurns, idx, idx+1)
			}
		}
		ps.touchSession(targetSid, hostID, ev.Seq, ev.Timestamp, ev.Type, nil)

	case protocol.EventTurnCompleted:
		var p protocol.TurnCompletedPayload
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return
		}
		turnID := p.TurnID
		if turnID == "" {
			turnID = ev.TurnID
		}
		if sid != "" {
			tl := ps.ensureTimeline(sid)
			for i := len(tl.Messages) - 1; i >= 0; i-- {
				if tl.Messages[i].Streaming && (turnID == "" || tl.Messages[i].TurnID == turnID) {
					if turnID == "" && ev.Seq > 0 && tl.Messages[i].Seq > ev.Seq {
						continue
					}
					ps.finalizeMessageDeltaBuf(sid, tl, i)
					tl.Messages[i].Streaming = false
					if !hasUserBarrierBetween(tl.Messages, i, ev.Seq) {
						advanceMessageProgress(&tl.Messages[i], ev.Seq, ev.Timestamp)
					}
				}
			}
			for i := len(tl.Thoughts) - 1; i >= 0; i-- {
				if !tl.Thoughts[i].Completed && (turnID == "" || tl.Thoughts[i].TurnID == turnID) {
					if turnID == "" && ev.Seq > 0 && tl.Thoughts[i].Seq > ev.Seq {
						continue
					}
					ps.finalizeThoughtDeltaBuf(sid, tl, i)
					tl.Thoughts[i].Completed = true
				}
			}
			sr := strings.ToLower(strings.TrimSpace(p.StopReason))
			nonNormalSR := normalizeNonNormalStopReason(p.StopReason)
			if nonNormalSR != "" {
				for i := len(tl.Messages) - 1; i >= 0; i-- {
					if tl.Messages[i].Role != protocol.RoleAssistant {
						continue
					}
					if turnID != "" && tl.Messages[i].TurnID != turnID {
						continue
					}
					if turnID == "" && ev.Seq > 0 && tl.Messages[i].Seq > ev.Seq {
						continue
					}
					tl.Messages[i].StopReason = nonNormalSR
					break
				}
			}
			toolTerminalStatus := "done"
			if sr == "error" || sr == "cancelled" || sr == "canceled" {
				toolTerminalStatus = "failed"
			}
			if finalizeTimelineOpenTools(tl, turnID, "", toolTerminalStatus) {
				ps.bumpActivityRev(sid)
			}
			ps.flushSessionDeltaBufs(sid)
			if sr != "error" && (ev.Seq == 0 || ev.Seq >= ps.sessionLastErrorSeq[sid]) {
				tl.LastError = nil
				if ev.Seq > ps.sessionErrorClearedSeq[sid] {
					ps.sessionErrorClearedSeq[sid] = ev.Seq
				}
			}
			var usageCopy *protocol.TokenUsage
			if p.Usage != nil {
				u := *p.Usage
				usageCopy = &u
			}
			if turnID != "" {
				if tl.Turns == nil {
					tl.Turns = make(map[string]TurnSummary)
				}
				prev := tl.Turns[turnID]
				prev.TurnID = turnID
				prev.StopReason = p.StopReason
				if !ev.Timestamp.IsZero() {
					prev.CompletedAt = ev.Timestamp
					if prev.LastActivityAt.IsZero() || ev.Timestamp.After(prev.LastActivityAt) {
						prev.LastActivityAt = ev.Timestamp
					}
				}
				durMs := p.DurationMs
				if !prev.StartedAt.IsZero() && !ev.Timestamp.IsZero() && ev.Timestamp.After(prev.StartedAt) {
					if eventWallMs := ev.Timestamp.Sub(prev.StartedAt).Milliseconds(); eventWallMs > durMs {
						durMs = eventWallMs
					}
				}
				prev.DurationMs = durMs
				if m := strings.TrimSpace(p.Model); m != "" {
					prev.Model = m
					if len(tl.ToolCalls) > 0 || len(tl.WorkLog) > 0 {
						ps.bumpActivityRev(sid)
					}
				}
				if ev.Seq > 0 {
					prev.CompletedSeq = ev.Seq
				}
				prev.Usage = usageCopy
				prev.Completed = true
				prev.LiveTokensPerSec = 0
				tl.Turns[turnID] = prev
				delete(ps.turnStreamTrack, turnTrackKey(sid, turnID))
			}
			isHistorical := ps.isHistoricalStatusEvent(sid, ev.Seq)
			nextStatus := protocol.SessionIdle
			if sr == "error" {
				nextStatus = protocol.SessionError
			}
			removedHistoricalApprovals := false
			if !isHistorical {
				delete(ps.approvals, sid)
				delete(ps.approvalHosts, sid)
				if ev.Seq > ps.sessionApprovalsClearedSeq[sid] {
					ps.sessionApprovalsClearedSeq[sid] = ev.Seq
				}
			} else {
				if ev.Seq > ps.sessionApprovalsClearedSeq[sid] {
					ps.sessionApprovalsClearedSeq[sid] = ev.Seq
				}
				if turnID != "" && len(ps.approvals[sid]) > 0 {
					kept := ps.approvals[sid][:0]
					for _, a := range ps.approvals[sid] {
						if strings.TrimSpace(a.TurnID) == turnID {
							removedHistoricalApprovals = true
							continue
						}
						kept = append(kept, a)
					}
					if removedHistoricalApprovals {
						if len(kept) == 0 {
							delete(ps.approvals, sid)
							delete(ps.approvalHosts, sid)
						} else {
							ps.approvals[sid] = kept
						}
					}
				}
			}
			ps.touchSession(sid, hostID, ev.Seq, ev.Timestamp, ev.Type, func(s *protocol.Session) {
				turnHarness := p.Harness
				if turnHarness == "" && turnID != "" {
					turnHarness = turnHarnessForTimeline(tl, turnID)
				}
				if turnHarness == "" {
					turnHarness = s.Harness
				}
				if turnHarness != "" && (ev.Seq == 0 || ev.Seq >= ps.sessionLastTurnHarnessSeq[sid]) {
					s.LastTurnHarness = turnHarness
					if ev.Seq > ps.sessionLastTurnHarnessSeq[sid] {
						ps.sessionLastTurnHarnessSeq[sid] = ev.Seq
					}
				}
				if turnHarness != "" {
					s.UsedHarnesses = MergeUsedHarnesses(s.UsedHarnesses, turnHarness)
				}
				if nextStatus != protocol.SessionError && !ev.Timestamp.IsZero() {
					if s.LastCompletedAt == nil || ev.Timestamp.After(*s.LastCompletedAt) {
						t := ev.Timestamp.UTC()
						s.LastCompletedAt = &t
					}
				}
				if !isHistorical {
					s.Status = nextStatus
					s.UnreadApprovals = 0
					if nextStatus != protocol.SessionError && sr != "cancelled" && sr != "canceled" {
						s.Unread = true
					}
				} else if removedHistoricalApprovals {
					s.UnreadApprovals = len(ps.approvals[sid])
				}
			})
			if !isHistorical {
				ps.recordAuthoritativeStatus(sid, ev.Seq, nextStatus)
			}
		}

	case protocol.EventMessageDelta:
		var p protocol.MessageDeltaPayload
		if err := json.Unmarshal(ev.Payload, &p); err != nil || sid == "" {
			return
		}
		role := p.Role
		if role == "" {
			role = protocol.RoleAssistant
		}
		msgID := p.MessageID
		if msgID == "" {
			msgID = fmt.Sprintf("msg-%s", ev.TurnID)
		}
		tl := ps.ensureTimeline(sid)
		idx, resolvedID, preBarrierIdx := findOrScopeTimelineMessageForEvent(tl.Messages, ev.TurnID, msgID, ev.Seq)
		effectiveTurnID := ev.TurnID
		if idx >= 0 {
			msg := &tl.Messages[idx]
			msgMaxSeq := max(msg.Seq, msg.LastSeq)
			if effectiveTurnID == "" {
				effectiveTurnID = msg.TurnID
			}
			if !msg.Streaming && ev.Seq > 0 && msgMaxSeq > ev.Seq {
				// Historical delta arriving for an already-completed message: preserve
				// completed text and Streaming=false; only lower Seq while retaining LastSeq.
				if msgMaxSeq > msg.LastSeq {
					msg.LastSeq = msgMaxSeq
				}
				if msg.Seq == 0 || ev.Seq < msg.Seq {
					msg.Seq = ev.Seq
				}
				if !ev.Timestamp.IsZero() && !msg.Timestamp.IsZero() && ev.Timestamp.Before(msg.Timestamp) {
					if msg.UpdatedAt.IsZero() || msg.Timestamp.After(msg.UpdatedAt) {
						msg.UpdatedAt = msg.Timestamp
					}
					msg.Timestamp = ev.Timestamp
				}
			} else {
				ps.appendMessageDelta(sid, tl, idx, ev.Seq, p.Delta)
				msg.Streaming = true
				if ev.Seq > 0 && msg.Seq > 0 && ev.Seq < msg.Seq {
					if msgMaxSeq > msg.LastSeq {
						msg.LastSeq = msgMaxSeq
					}
					msg.Seq = ev.Seq
				}
				if !ev.Timestamp.IsZero() && !msg.Timestamp.IsZero() && ev.Timestamp.Before(msg.Timestamp) {
					if msg.UpdatedAt.IsZero() || msg.Timestamp.After(msg.UpdatedAt) {
						msg.UpdatedAt = msg.Timestamp
					}
					msg.Timestamp = ev.Timestamp
				}
				advanceMessageProgress(msg, ev.Seq, ev.Timestamp)
			}
			if msg.Role == protocol.RoleAssistant && msg.Harness == "" {
				tid := msg.TurnID
				if tid == "" {
					tid = ev.TurnID
				}
				msg.Harness = turnHarnessForTimeline(tl, tid)
			}
		} else {
			if preBarrierIdx >= 0 && tl.Messages[preBarrierIdx].Streaming {
				ps.finalizeMessageDeltaBuf(sid, tl, preBarrierIdx)
				tl.Messages[preBarrierIdx].Streaming = false
			}
			var msgHarness protocol.HarnessKind
			if role == protocol.RoleAssistant {
				msgHarness = turnHarnessForTimeline(tl, ev.TurnID)
			}
			alreadyDoneTurn := ev.TurnID != "" && tl.Turns[ev.TurnID].Completed &&
				(ev.Seq == 0 || tl.Turns[ev.TurnID].CompletedSeq == 0 || ev.Seq < tl.Turns[ev.TurnID].CompletedSeq)
			var stopReason string
			if alreadyDoneTurn && role == protocol.RoleAssistant {
				stopReason = normalizeNonNormalStopReason(tl.Turns[ev.TurnID].StopReason)
			}
			tl.Messages = append(tl.Messages, TimelineMessage{
				ID:         resolvedID,
				Seq:        ev.Seq,
				TurnID:     ev.TurnID,
				Role:       role,
				Harness:    msgHarness,
				Content:    p.Delta,
				Streaming:  !alreadyDoneTurn,
				StopReason: stopReason,
				Timestamp:  ev.Timestamp,
			})
		}
		if role == protocol.RoleAssistant {
			ps.recordTurnDelta(tl, sid, effectiveTurnID, p.Delta, ev.Timestamp)
		}
		isFreshLive := ev.Seq == 0 || ps.sessionSyntheticPlaceholder[sid] || (ps.sessionStatusSeq[sid] > 0 && ev.Seq > ps.sessionStatusSeq[sid])
		ps.touchSession(sid, hostID, ev.Seq, ev.Timestamp, ev.Type, func(s *protocol.Session) {
			if isFreshLive && s.Status == protocol.SessionIdle {
				s.Status = protocol.SessionRunning
			}
		})

	case protocol.EventMessageCompleted:
		var p protocol.MessageCompletedPayload
		if err := json.Unmarshal(ev.Payload, &p); err != nil || sid == "" {
			return
		}
		role := p.Role
		if role == "" {
			role = protocol.RoleAssistant
		}
		tl := ps.ensureTimeline(sid)
		msgID := p.MessageID
		if msgID == "" {
			if ev.TurnID != "" {
				for i := len(tl.Messages) - 1; i >= 0; i-- {
					m := &tl.Messages[i]
					if m.TurnID == ev.TurnID && m.Role == role && m.Streaming && !hasUserBarrierBetween(tl.Messages, i, ev.Seq) {
						msgID = m.ID
						break
					}
				}
				if msgID == "" {
					msgID = fmt.Sprintf("msg-%s", ev.TurnID)
				}
			} else {
				msgID = fmt.Sprintf("msg-%d", ev.Seq)
			}
		}
		idx, resolvedID, preBarrierIdx := findOrScopeTimelineMessageForEvent(tl.Messages, ev.TurnID, msgID, ev.Seq)
		if idx >= 0 {
			msg := &tl.Messages[idx]
			msgMaxSeq := max(msg.Seq, msg.LastSeq)
			if !msg.Streaming && ev.Seq > 0 && msgMaxSeq > ev.Seq {
				// Out-of-order older completion behind an already-completed message: keep newer text.
				if msgMaxSeq > msg.LastSeq {
					msg.LastSeq = msgMaxSeq
				}
				if msg.Seq == 0 || ev.Seq < msg.Seq {
					msg.Seq = ev.Seq
				}
			} else {
				if p.Content != "" {
					ps.finalizeMessageDeltaBuf(sid, tl, idx)
					finalContent := p.Content
					// If pre-steer message(s) with the same base ID were split by steer barrier(s)
					// and a legacy harness emitted combined (pre+post) text in EventMessageCompleted,
					// preserve only the post-steer suffix on the post-steer segment.
					if preBarrierIdx >= 0 && preBarrierIdx < idx {
						finalContent = stripSteerCombinedPrefix(tl.Messages, idx, ev.TurnID, msgID, finalContent, tl.Messages[idx].Content)
					}
					ps.dropMessageDeltaBuf(sid, tl.Messages[idx].ID)
					tl.Messages[idx].Content = finalContent
				} else {
					ps.finalizeMessageDeltaBuf(sid, tl, idx)
				}
				tl.Messages[idx].Streaming = false
				if ev.Seq > 0 && msg.Seq > 0 && ev.Seq < msg.Seq {
					if msgMaxSeq > msg.LastSeq {
						msg.LastSeq = msgMaxSeq
					}
					msg.Seq = ev.Seq
				}
				advanceMessageProgress(&tl.Messages[idx], ev.Seq, ev.Timestamp)
			}
			if tl.Messages[idx].Role == protocol.RoleAssistant && tl.Messages[idx].Harness == "" {
				tid := tl.Messages[idx].TurnID
				if tid == "" {
					tid = ev.TurnID
				}
				tl.Messages[idx].Harness = turnHarnessForTimeline(tl, tid)
			}
			if tl.Messages[idx].Role == protocol.RoleAssistant && tl.Messages[idx].StopReason == "" {
				tid := tl.Messages[idx].TurnID
				if tid == "" {
					tid = ev.TurnID
				}
				if tid != "" {
					if ts, ok := tl.Turns[tid]; ok && ts.Completed {
						tl.Messages[idx].StopReason = normalizeNonNormalStopReason(ts.StopReason)
					}
				}
			}
		} else if preBarrierIdx >= 0 && tl.Messages[preBarrierIdx].Streaming {
			// A pre-steer streaming message had its completion flush arrive right after the
			// steer event: finalize it cleanly without duplicating it below the steer barrier,
			// and only start a new post-steer message if p.Content carries distinct post-steer text.
			ps.finalizeMessageDeltaBuf(sid, tl, preBarrierIdx)
			tl.Messages[preBarrierIdx].Streaming = false
			existingContent := tl.Messages[preBarrierIdx].Content
			if p.Content != "" && strings.TrimSpace(p.Content) != strings.TrimSpace(existingContent) {
				postContent := stripSteerCombinedPrefix(tl.Messages, len(tl.Messages), ev.TurnID, msgID, p.Content, "")
				if strings.TrimSpace(postContent) != "" {
					var msgHarness protocol.HarnessKind
					if role == protocol.RoleAssistant {
						msgHarness = turnHarnessForTimeline(tl, ev.TurnID)
					}
					tl.Messages = append(tl.Messages, TimelineMessage{
						ID:        resolvedID,
						Seq:       ev.Seq,
						TurnID:    ev.TurnID,
						Role:      role,
						Harness:   msgHarness,
						Content:   postContent,
						Streaming: false,
						Timestamp: ev.Timestamp,
					})
				}
			}
		} else {
			var msgHarness protocol.HarnessKind
			if role == protocol.RoleAssistant {
				msgHarness = turnHarnessForTimeline(tl, ev.TurnID)
			}
			var stopReason string
			if role == protocol.RoleAssistant && ev.TurnID != "" {
				if ts, ok := tl.Turns[ev.TurnID]; ok && ts.Completed {
					stopReason = normalizeNonNormalStopReason(ts.StopReason)
				}
			}
			tl.Messages = append(tl.Messages, TimelineMessage{
				ID:         resolvedID,
				Seq:        ev.Seq,
				TurnID:     ev.TurnID,
				Role:       role,
				Harness:    msgHarness,
				Content:    p.Content,
				Streaming:  false,
				StopReason: stopReason,
				Timestamp:  ev.Timestamp,
			})
		}
		ps.touchSession(sid, hostID, ev.Seq, ev.Timestamp, ev.Type, nil)

	case protocol.EventThoughtDelta:
		var p protocol.ThoughtDeltaPayload
		if err := json.Unmarshal(ev.Payload, &p); err != nil || sid == "" {
			return
		}
		thID := p.ThoughtID
		if thID == "" {
			thID = fmt.Sprintf("th-%s", ev.TurnID)
		}
		tl := ps.ensureTimeline(sid)
		idx, resolvedID := findOrScopeThoughtBlockForEvent(tl.Thoughts, tl.Messages, ev.TurnID, thID, ev.Seq, p.Delta != "")
		effectiveTurnID := ev.TurnID
		if idx >= 0 {
			tb := &tl.Thoughts[idx]
			tbMaxSeq := max(tb.Seq, tb.LastSeq)
			if effectiveTurnID == "" {
				effectiveTurnID = tb.TurnID
			}
			ps.appendThoughtDelta(sid, tl, idx, ev.Seq, p.Delta)
			if ev.Seq > 0 {
				if tb.Seq > 0 && ev.Seq < tb.Seq {
					if tbMaxSeq > tb.LastSeq {
						tb.LastSeq = tbMaxSeq
					}
					tb.Seq = ev.Seq
				} else if ev.Seq > tb.LastSeq && ev.Seq > tb.Seq {
					tb.LastSeq = ev.Seq
				}
			}
			if !ev.Timestamp.IsZero() && !tb.Timestamp.IsZero() && ev.Timestamp.Before(tb.Timestamp) {
				tb.Timestamp = ev.Timestamp
			}
			if p.DurationMs > 0 && (tb.DurationMs == 0 || ev.Seq == 0 || ev.Seq >= tbMaxSeq) {
				tb.DurationMs = p.DurationMs
			}
			if p.Completed {
				ps.finalizeThoughtDeltaBuf(sid, tl, idx)
				tb.Completed = true
			}
		} else {
			alreadyDoneTurn := ev.TurnID != "" && tl.Turns[ev.TurnID].Completed &&
				(ev.Seq == 0 || tl.Turns[ev.TurnID].CompletedSeq == 0 || ev.Seq < tl.Turns[ev.TurnID].CompletedSeq)
			tl.Thoughts = append(tl.Thoughts, ThoughtBlock{
				ThoughtID:  resolvedID,
				Seq:        ev.Seq,
				TurnID:     ev.TurnID,
				Content:    p.Delta,
				DurationMs: p.DurationMs,
				Completed:  p.Completed || alreadyDoneTurn,
				Timestamp:  ev.Timestamp,
			})
		}
		ps.recordTurnDelta(tl, sid, effectiveTurnID, p.Delta, ev.Timestamp)
		isFreshLive := !p.Completed && (ev.Seq == 0 || ps.sessionSyntheticPlaceholder[sid] || (ps.sessionStatusSeq[sid] > 0 && ev.Seq > ps.sessionStatusSeq[sid]))
		ps.touchSession(sid, hostID, ev.Seq, ev.Timestamp, ev.Type, func(s *protocol.Session) {
			if isFreshLive && s.Status == protocol.SessionIdle {
				s.Status = protocol.SessionRunning
			}
		})

	case protocol.EventWorkLogEntry:
		var p protocol.WorkLogPayload
		if err := json.Unmarshal(ev.Payload, &p); err != nil || sid == "" {
			return
		}
		if strings.TrimSpace(p.TurnID) == "" && strings.TrimSpace(ev.TurnID) != "" {
			p.TurnID = strings.TrimSpace(ev.TurnID)
		}
		if p.Seq == 0 && ev.Seq > 0 {
			p.Seq = ev.Seq
		}
		p.FilePaths = slices.Clone(p.FilePaths)
		p.Subagent = cloneSubagentRunMeta(p.Subagent)
		tl := ps.ensureTimeline(sid)
		subagentHarness := protocol.HarnessKind("")
		if p.Subagent != nil {
			subagentHarness = CanonicalHarnessKind(p.Subagent.Harness)
		}
		recordSubagentHarness := func(s *protocol.Session) {
			if subagentHarness != "" {
				s.UsedHarnesses = MergeUsedHarnesses(s.UsedHarnesses, subagentHarness)
			}
		}
		if p.EntryID != "" {
			idx := findWorkLogIndexReverse(tl.WorkLog, p.EntryID, p.TurnID)
			if idx >= 0 {
				existing := tl.WorkLog[idx]
				wlKey := workLogProgressKey(firstNonEmptyStr(existing.TurnID, p.TurnID), p.EntryID)
				existingMaxSeq := existing.Seq
				if m := ps.workLogMaxSeq[sid]; m != nil && m[wlKey] > existingMaxSeq {
					existingMaxSeq = m[wlKey]
				}
				isOlder := ev.Seq > 0 && existingMaxSeq > ev.Seq
				// Preserve distinct prior progress summaries across merges so Collab.Updates
				// stays populated in live and replayed sessions.
				ps.recordWorkLogProgressSummary(sid, wlKey, existing, p, ev.Timestamp, isOlder)
				if isOlder {
					tl.WorkLog[idx] = mergeWorkLogPayload(p, existing)
				} else {
					tl.WorkLog[idx] = mergeWorkLogPayload(existing, p)
				}
				if ev.Seq > 0 {
					if ps.workLogMaxSeq[sid] == nil {
						ps.workLogMaxSeq[sid] = make(map[string]uint64)
					}
					if ev.Seq > ps.workLogMaxSeq[sid][wlKey] {
						ps.workLogMaxSeq[sid][wlKey] = ev.Seq
					}
				}
				ps.bumpActivityRev(sid)
				ps.touchSession(sid, hostID, ev.Seq, ev.Timestamp, ev.Type, recordSubagentHarness)
				return
			}
			if ev.Seq > 0 {
				wlKey := workLogProgressKey(p.TurnID, p.EntryID)
				if ps.workLogMaxSeq[sid] == nil {
					ps.workLogMaxSeq[sid] = make(map[string]uint64)
				}
				if ev.Seq > ps.workLogMaxSeq[sid][wlKey] {
					ps.workLogMaxSeq[sid][wlKey] = ev.Seq
				}
			}
		}
		tl.WorkLog = append(tl.WorkLog, p)
		ps.bumpActivityRev(sid)
		ps.touchSession(sid, hostID, ev.Seq, ev.Timestamp, ev.Type, recordSubagentHarness)

	case protocol.EventToolCallStarted:
		var p protocol.ToolCallPayload
		if err := json.Unmarshal(ev.Payload, &p); err != nil || sid == "" {
			return
		}
		tl := ps.ensureTimeline(sid)
		boundedIn := boundProjectedToolInputFor(p.Name, p.Kind, p.Input)
		tc := ToolCallState{
			ToolCallID: p.ToolCallID,
			Seq:        ev.Seq,
			TurnID:     ev.TurnID,
			Name:       p.Name,
			Kind:       p.Kind,
			Input:      boundedIn,
			Locations:  slices.Clone(p.Locations),
			Status:     p.Status,
			Timestamp:  ev.Timestamp,
		}
		idx := findToolCallIndexReverse(tl.ToolCalls, p.ToolCallID, ev.TurnID)
		if idx >= 0 {
			existing := tl.ToolCalls[idx]
			existingMaxSeq := max(existing.Seq, existing.LastSeq)
			if ev.Seq > 0 && existingMaxSeq > ev.Seq {
				// Out-of-order historical ToolCallStarted arriving after a newer ToolCallUpdated:
				// merge missing metadata without clobbering newer terminal status/output/stats/approval.
				if existing.Output != "" {
					ps.preserveToolOutputSeqBeforeLowering(
						sid,
						idx,
						firstNonEmptyStr(existing.TurnID, ev.TurnID),
						existing.ToolCallID,
						existing.Seq,
						existingMaxSeq,
						existing.Output,
					)
				}
				merged := existing
				if existingMaxSeq > merged.LastSeq {
					merged.LastSeq = existingMaxSeq
				}
				if merged.Seq == 0 || ev.Seq < merged.Seq {
					merged.Seq = ev.Seq
				}
				if strings.TrimSpace(merged.TurnID) == "" && strings.TrimSpace(ev.TurnID) != "" {
					merged.TurnID = ev.TurnID
				}
				if strings.TrimSpace(merged.Name) == "" && strings.TrimSpace(p.Name) != "" {
					merged.Name = p.Name
				}
				if strings.TrimSpace(merged.Kind) == "" && strings.TrimSpace(p.Kind) != "" {
					merged.Kind = p.Kind
				}
				if len(bytes.TrimSpace(merged.Input)) == 0 && len(bytes.TrimSpace(boundedIn)) > 0 {
					merged.Input = boundedIn
				}
				if len(merged.Locations) == 0 && len(p.Locations) > 0 {
					merged.Locations = slices.Clone(p.Locations)
				}
				if strings.TrimSpace(merged.Status) == "" && strings.TrimSpace(p.Status) != "" {
					merged.Status = p.Status
				}
				if !ev.Timestamp.IsZero() && (merged.Timestamp.IsZero() || ev.Timestamp.Before(merged.Timestamp)) {
					if merged.UpdatedAt.IsZero() && !merged.Timestamp.IsZero() {
						merged.UpdatedAt = merged.Timestamp
					}
					merged.Timestamp = ev.Timestamp
				}
				tl.ToolCalls[idx] = merged
			} else {
				if tc.ApprovalDecision == "" {
					tc.ApprovalDecision = existing.ApprovalDecision
				}
				tl.ToolCalls[idx] = tc
			}
		} else {
			tl.ToolCalls = append(tl.ToolCalls, tc)
		}
		ps.bumpActivityRev(sid)
		ps.recordTurnToolActivity(tl, sid, ev.TurnID, ev.Timestamp)
		isFreshLive := IsActivityStatusActive(p.Status) && (ev.Seq == 0 || ps.sessionSyntheticPlaceholder[sid] || (ps.sessionStatusSeq[sid] > 0 && ev.Seq > ps.sessionStatusSeq[sid]))
		ps.touchSession(sid, hostID, ev.Seq, ev.Timestamp, ev.Type, func(s *protocol.Session) {
			if isFreshLive && s.Status == protocol.SessionIdle {
				s.Status = protocol.SessionRunning
			}
		})

	case protocol.EventToolCallUpdated:
		var p protocol.ToolCallUpdatePayload
		if err := json.Unmarshal(ev.Payload, &p); err != nil || sid == "" {
			return
		}
		tl := ps.ensureTimeline(sid)
		idx := findToolCallIndexReverse(tl.ToolCalls, p.ToolCallID, ev.TurnID)
		if idx >= 0 {
			existingMaxSeq := max(tl.ToolCalls[idx].Seq, tl.ToolCalls[idx].LastSeq)
			isOlder := ev.Seq > 0 && existingMaxSeq > ev.Seq
			if p.OutputDelta != "" {
				ps.appendToolOutputDelta(sid, tl, idx, ev.Seq, p.OutputDelta)
			}
			if isOlder {
				if existingMaxSeq > tl.ToolCalls[idx].LastSeq {
					tl.ToolCalls[idx].LastSeq = existingMaxSeq
				}
				if tl.ToolCalls[idx].Seq == 0 || ev.Seq < tl.ToolCalls[idx].Seq {
					tl.ToolCalls[idx].Seq = ev.Seq
				}
				if strings.TrimSpace(tl.ToolCalls[idx].TurnID) == "" && strings.TrimSpace(ev.TurnID) != "" {
					tl.ToolCalls[idx].TurnID = ev.TurnID
				}
				if p.Status != "" && (strings.TrimSpace(tl.ToolCalls[idx].Status) == "" || (IsToolCallActive(tl.ToolCalls[idx].Status) && !IsToolCallActive(p.Status))) {
					tl.ToolCalls[idx].Status = p.Status
				}
				if len(tl.ToolCalls[idx].Locations) == 0 && len(p.Locations) > 0 {
					tl.ToolCalls[idx].Locations = slices.Clone(p.Locations)
				}
				if tl.ToolCalls[idx].Additions == 0 && p.Additions != 0 {
					tl.ToolCalls[idx].Additions = p.Additions
				}
				if tl.ToolCalls[idx].Deletions == 0 && p.Deletions != 0 {
					tl.ToolCalls[idx].Deletions = p.Deletions
				}
				if !ev.Timestamp.IsZero() && ev.Timestamp.After(tl.ToolCalls[idx].UpdatedAt) {
					tl.ToolCalls[idx].UpdatedAt = ev.Timestamp
				}
			} else {
				if ev.Seq > 0 && ev.Seq > tl.ToolCalls[idx].LastSeq && ev.Seq > tl.ToolCalls[idx].Seq {
					tl.ToolCalls[idx].LastSeq = ev.Seq
				}
				if p.Status != "" {
					tl.ToolCalls[idx].Status = p.Status
				}
				if len(p.Locations) > 0 {
					tl.ToolCalls[idx].Locations = slices.Clone(p.Locations)
				}
				if p.Additions != 0 {
					tl.ToolCalls[idx].Additions = p.Additions
				}
				if p.Deletions != 0 {
					tl.ToolCalls[idx].Deletions = p.Deletions
				}
				if !ev.Timestamp.IsZero() {
					tl.ToolCalls[idx].UpdatedAt = ev.Timestamp
				}
			}
			if !IsToolCallActive(tl.ToolCalls[idx].Status) && ps.batchDepth == 0 {
				ps.finalizeToolOutputDeltaBuf(sid, tl, idx)
			}
		} else {
			tl.ToolCalls = append(tl.ToolCalls, ToolCallState{
				ToolCallID: p.ToolCallID,
				Seq:        ev.Seq,
				TurnID:     ev.TurnID,
				Output:     appendBoundedToolOutput("", p.OutputDelta, maxProjectedToolOutputRunes),
				Locations:  slices.Clone(p.Locations),
				Additions:  p.Additions,
				Deletions:  p.Deletions,
				Status:     p.Status,
				Timestamp:  ev.Timestamp,
				UpdatedAt:  ev.Timestamp,
			})
		}
		ps.bumpActivityRev(sid)
		toolTurnID := ev.TurnID
		if toolTurnID == "" && idx >= 0 {
			toolTurnID = tl.ToolCalls[idx].TurnID
		}
		ps.recordTurnToolActivity(tl, sid, toolTurnID, ev.Timestamp)
		ps.touchSession(sid, hostID, ev.Seq, ev.Timestamp, ev.Type, nil)

	case protocol.EventDiffUpdated:
		var p protocol.DiffUpdatedPayload
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return
		}
		if sid != "" && ev.Seq > 0 && ps.sessionDiffSeq[sid] > ev.Seq {
			ps.touchSession(sid, hostID, ev.Seq, ev.Timestamp, ev.Type, nil)
			return
		}
		if sid != "" && ev.Seq > ps.sessionDiffSeq[sid] {
			ps.sessionDiffSeq[sid] = ev.Seq
		}
		wtID := strings.TrimSpace(p.WorktreeID)
		isGit := true
		if sid != "" && !ps.sessionIsGitLocked(sid) {
			isGit = false
		} else if wtID != "" && !ps.worktreeIsGitLocked(wtID) {
			isGit = false
		}
		if !isGit {
			if sid != "" {
				delete(ps.diffs, sid)
				ps.touchSession(sid, hostID, ev.Seq, ev.Timestamp, ev.Type, func(s *protocol.Session) {
					s.Additions = 0
					s.Deletions = 0
				})
			}
			if wtID != "" {
				delete(ps.diffs, wtID)
				ps.bumpWorktreeSessionsRev(wtID)
			}
			return
		}
		p.Files = cloneDiffFileStats(p.Files)
		p.WorktreeID = wtID
		if ps.mobileClient {
			p = boundMobileStoredDiff(p)
		}
		if sid != "" {
			ps.diffs[sid] = p
		}
		if wtID != "" {
			ps.diffs[wtID] = cloneDiffPayload(p)
			ps.bumpWorktreeSessionsRev(wtID)
		}
		if sid != "" {
			ps.touchSession(sid, hostID, ev.Seq, ev.Timestamp, ev.Type, func(s *protocol.Session) {
				s.Additions = p.TotalAdditions
				s.Deletions = p.TotalDeletions
			})
		}

	case protocol.EventPlanUpdated:
		var p protocol.PlanUpdatedPayload
		if err := json.Unmarshal(ev.Payload, &p); err != nil || sid == "" {
			return
		}
		if ev.Seq > 0 && ps.sessionPlanSeq[sid] > ev.Seq {
			ps.touchSession(sid, hostID, ev.Seq, ev.Timestamp, ev.Type, nil)
			return
		}
		if ev.Seq > ps.sessionPlanSeq[sid] {
			ps.sessionPlanSeq[sid] = ev.Seq
		}
		ps.plans[sid] = cloneNonNilSlice(p.Steps)
		ps.touchSession(sid, hostID, ev.Seq, ev.Timestamp, ev.Type, nil)

	case protocol.EventCommandsUpdated:
		var p protocol.CommandsUpdatedPayload
		if err := json.Unmarshal(ev.Payload, &p); err != nil || sid == "" {
			return
		}
		ps.SetSessionCommands(sid, p.Commands)
		ps.touchSession(sid, hostID, ev.Seq, ev.Timestamp, ev.Type, nil)

	case protocol.EventApprovalRequested:
		var req protocol.ApprovalRequest
		if err := json.Unmarshal(ev.Payload, &req); err != nil {
			return
		}
		if req.SessionID == "" {
			req.SessionID = sid
		}
		req.Options = slices.Clone(req.Options)
		targetSid := req.SessionID
		if targetSid == "" {
			return
		}
		// Never resurrect an approval that was already resolved or superseded by a later
		// turn completion / session settlement / authoritative approval.list snapshot.
		if reqTurnID := strings.TrimSpace(req.TurnID); reqTurnID != "" {
			if tl := ps.timelines[targetSid]; tl != nil && tl.Turns[reqTurnID].Completed {
				ps.touchSession(targetSid, hostID, ev.Seq, ev.Timestamp, ev.Type, nil)
				return
			}
		}
		if resolvedMap := ps.sessionResolvedApprovals[targetSid]; resolvedMap != nil {
			if rec, resolved := resolvedMap[req.ApprovalID]; resolved && (ev.Seq == 0 || rec.seq >= ev.Seq) {
				if rec.decision != "" {
					if tl := ps.timelines[targetSid]; tl != nil {
						if attachApprovalDecisionToToolCall(tl, &req, rec.decision) {
							ps.bumpActivityRev(targetSid)
						}
					}
				}
				ps.touchSession(targetSid, hostID, ev.Seq, ev.Timestamp, ev.Type, nil)
				return
			}
		}
		if ev.Seq > 0 {
			if clrSeq := ps.sessionApprovalsClearedSeq[targetSid]; clrSeq > 0 && ev.Seq <= clrSeq {
				ps.touchSession(targetSid, hostID, ev.Seq, ev.Timestamp, ev.Type, nil)
				return
			}
			if authSeq := ps.sessionAuthoritativeApprovalsSeq[targetSid]; authSeq > 0 && ev.Seq <= authSeq {
				if !slices.ContainsFunc(ps.approvals[targetSid], func(a protocol.ApprovalRequest) bool {
					return a.ApprovalID == req.ApprovalID
				}) {
					ps.touchSession(targetSid, hostID, ev.Seq, ev.Timestamp, ev.Type, nil)
					return
				}
			}
			if ps.isHistoricalStatusEvent(targetSid, ev.Seq) {
				if existing, ok := ps.sessions[targetSid]; ok &&
					existing.Status != protocol.SessionWaitingApproval &&
					existing.UnreadApprovals == 0 {
					ps.touchSession(targetSid, hostID, ev.Seq, ev.Timestamp, ev.Type, nil)
					return
				}
			}
		}
		list := ps.approvals[targetSid]
		idx := slices.IndexFunc(list, func(a protocol.ApprovalRequest) bool {
			return a.ApprovalID == req.ApprovalID
		})
		if idx >= 0 {
			list[idx] = req
		} else {
			list = append(list, req)
		}
		ps.approvals[targetSid] = list
		if hostID != "" {
			ps.approvalHosts[targetSid] = hostID
		} else if sess, ok := ps.sessions[targetSid]; ok && sess.HostID != "" {
			ps.approvalHosts[targetSid] = sess.HostID
		}
		isHistorical := ps.isHistoricalStatusEvent(targetSid, ev.Seq)
		ps.touchSession(targetSid, hostID, ev.Seq, ev.Timestamp, ev.Type, func(s *protocol.Session) {
			s.UnreadApprovals = len(ps.approvals[targetSid])
			if !isHistorical {
				s.Status = protocol.SessionWaitingApproval
			}
		})
		if !isHistorical {
			ps.recordAuthoritativeStatus(targetSid, ev.Seq, protocol.SessionWaitingApproval)
		}

	case protocol.EventApprovalResolved:
		var res protocol.ApprovalResolution
		if err := json.Unmarshal(ev.Payload, &res); err != nil {
			return
		}
		targetSid := res.SessionID
		if targetSid == "" {
			targetSid = sid
		}
		matchedReq, matchedSid := ps.findApprovalByID(targetSid, res.ApprovalID)
		if targetSid == "" && matchedSid != "" {
			targetSid = matchedSid
		}
		ps.removeApprovalByID(targetSid, res.ApprovalID)
		if targetSid != "" {
			decision := normalizeApprovalDecision(res.Decision)
			if strings.TrimSpace(res.ApprovalID) != "" {
				if ps.sessionResolvedApprovals[targetSid] == nil {
					ps.sessionResolvedApprovals[targetSid] = make(map[string]resolvedApprovalRecord)
				}
				recSeq := ev.Seq
				if recSeq == 0 {
					recSeq = 1
				}
				prevRec := ps.sessionResolvedApprovals[targetSid][res.ApprovalID]
				if recSeq >= prevRec.seq {
					ps.sessionResolvedApprovals[targetSid][res.ApprovalID] = resolvedApprovalRecord{
						seq:      recSeq,
						decision: decision,
					}
				}
			}
			if decision != "" {
				if tl := ps.timelines[targetSid]; tl != nil {
					if attachApprovalDecisionToToolCall(tl, matchedReq, decision) {
						ps.bumpActivityRev(targetSid)
					}
				}
			}
			isCancelledFallback := res.Decision == protocol.DecisionDeny &&
				(res.Note == "cancelled" || res.Note == "context_cancelled" || res.Note == "context canceled" || res.Note == "daemon_shutdown")
			isHistorical := ps.isHistoricalStatusEvent(targetSid, ev.Seq)
			var nextStatus protocol.SessionStatus
			ps.touchSession(targetSid, hostID, ev.Seq, ev.Timestamp, ev.Type, func(s *protocol.Session) {
				remaining := len(ps.approvals[targetSid])
				s.UnreadApprovals = remaining
				if !isHistorical && remaining == 0 && s.Status == protocol.SessionWaitingApproval {
					if isCancelledFallback {
						nextStatus = ps.nextStatusAfterClearingWaitingApproval(targetSid, res.Note)
					} else {
						nextStatus = ps.nextStatusAfterClearingWaitingApproval(targetSid, "")
					}
					s.Status = nextStatus
				}
			})
			if nextStatus != "" {
				ps.recordAuthoritativeStatus(targetSid, ev.Seq, nextStatus)
			}
		}

	case protocol.EventSessionError:
		var p protocol.SessionErrorPayload
		if err := json.Unmarshal(ev.Payload, &p); err != nil || sid == "" {
			return
		}
		if p.Error.Args != nil {
			p.Error.Args = maps.Clone(p.Error.Args)
		}
		tl := ps.ensureTimeline(sid)
		cp := p
		isHistorical := ps.isHistoricalStatusEvent(sid, ev.Seq)
		staleError := false
		if ev.Seq > 0 {
			if clrSeq := ps.sessionErrorClearedSeq[sid]; clrSeq > 0 && ev.Seq <= clrSeq {
				staleError = true
			} else if lastErrSeq := ps.sessionLastErrorSeq[sid]; lastErrSeq > 0 && ev.Seq < lastErrSeq {
				staleError = true
			} else if isHistorical {
				if existing, ok := ps.sessions[sid]; ok && existing.Status != protocol.SessionError {
					staleError = true
				}
			}
		}
		if !staleError {
			tl.LastError = &cp
			if ev.Seq > ps.sessionLastErrorSeq[sid] {
				ps.sessionLastErrorSeq[sid] = ev.Seq
			}
		}
		shouldSettleError := !p.Recoverable || protocol.IsQuotaExhaustedRPCError(&cp.Error)
		if !isHistorical && shouldSettleError {
			ps.clearTimelineStreamingForSession(sid, tl)
			ps.cleanupSessionTurnTrackers(sid)
			if finalizeTimelineOpenTools(tl, ev.TurnID, "", "failed") {
				ps.bumpActivityRev(sid)
			}
		}
		ps.touchSession(sid, hostID, ev.Seq, ev.Timestamp, ev.Type, func(s *protocol.Session) {
			if !isHistorical && shouldSettleError {
				s.Status = protocol.SessionError
			}
		})
		if !isHistorical && shouldSettleError {
			ps.recordAuthoritativeStatus(sid, ev.Seq, protocol.SessionError)
		}

	case protocol.EventPeerMessage:
		var msg protocol.PeerMessage
		if err := decodeSingleOrWrapped(ev.Payload, "message", &msg); err != nil {
			return
		}
		if strings.TrimSpace(msg.ID) == "" && strings.TrimSpace(msg.Body) == "" {
			return
		}
		if strings.TrimSpace(msg.ID) == "" && ev.Seq > 0 {
			msg.ID = fmt.Sprintf("pmsg-%d", ev.Seq)
		}
		if msg.DeliveredSeq == 0 && ev.Seq > 0 {
			msg.DeliveredSeq = ev.Seq
		}
		if msg.CreatedAt.IsZero() && !ev.Timestamp.IsZero() {
			msg.CreatedAt = ev.Timestamp
		}
		ps.projectPeerMessage(sid, msg)
		if sid != "" {
			if _, exists := ps.sessions[sid]; exists {
				ps.touchSession(sid, hostID, ev.Seq, ev.Timestamp, ev.Type, nil)
			}
		}

	case protocol.EventPeerPresenceUpdated:
		var p protocol.PeerPresenceUpdatedPayload
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return
		}
		ps.setPeerPresences(p.ProjectID, p.Peers)

	case protocol.EventPeerOverlapUpdated:
		var p protocol.PeerOverlapUpdatedPayload
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return
		}
		projID := strings.TrimSpace(p.ProjectID)
		if projID == "" && len(p.Overlaps) > 0 {
			projID = strings.TrimSpace(p.Overlaps[0].ProjectID)
		}
		if projID == "" && sid != "" {
			if sess, ok := ps.sessions[sid]; ok {
				projID = strings.TrimSpace(sess.ProjectID)
			}
		}
		ps.setPeerOverlaps(projID, p.Overlaps)

	case protocol.EventSessionBackgroundUpdated:
		var p protocol.SessionBackgroundPayload
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return
		}
		if sid == "" {
			return
		}
		normItems := protocol.NormalizeBackgroundActivities(p.BackgroundActivities)
		subagents := max(0, p.BackgroundSubagents)
		tools := max(0, p.BackgroundTools)
		if len(normItems) > 0 {
			iSub, iTool := protocol.SummarizeBackgroundActivities(normItems)
			subagents = max(subagents, iSub)
			tools = max(tools, iTool)
		}
		if sess, ok := ps.sessions[sid]; ok {
			if sess.BackgroundSubagents != subagents ||
				sess.BackgroundTools != tools ||
				!protocol.EqualBackgroundActivities(sess.BackgroundActivities, normItems) {
				sess.BackgroundSubagents = subagents
				sess.BackgroundTools = tools
				sess.BackgroundActivities = normItems
				ps.sessions[sid] = sess
				ps.bumpSessionRev(sid)
			}
		}

	case protocol.EventPeerPolicyUpdated:
		var p protocol.PeerPolicyUpdatedPayload
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return
		}
		ps.setPeerPolicy(hostID, p.ProjectID, p.Policy)
	}
	if !isBackfill && sid != "" {
		ps.recordHydratedTimelineAccess(sid)
	}
}

func (ps *projectionStore) projectPeerMessage(envelopeSessionID string, msg protocol.PeerMessage) {
	ps.projectPeerMessageCore(envelopeSessionID, msg, true, nil)
}

func (ps *projectionStore) projectPeerMessagesBatch(envelopeSessionID string, msgs []protocol.PeerMessage) {
	if len(msgs) == 0 {
		return
	}
	affected := make(map[string]struct{}, 8)
	for _, msg := range msgs {
		ps.projectPeerMessageCore(envelopeSessionID, msg, false, affected)
	}
	for sid := range affected {
		if tl := ps.timelines[sid]; tl != nil {
			sortPeerMessages(tl.PeerMessages)
		}
	}
}

func (ps *projectionStore) projectPeerMessageCore(
	envelopeSessionID string,
	msg protocol.PeerMessage,
	sortNow bool,
	affected map[string]struct{},
) {
	cp := clonePeerMessage(msg)
	cp.ID = strings.TrimSpace(cp.ID)
	cp.ProjectID = strings.TrimSpace(cp.ProjectID)
	cp.FromSessionID = strings.TrimSpace(cp.FromSessionID)
	cp.ToSessionID = strings.TrimSpace(cp.ToSessionID)

	targets := make(map[string]struct{}, 4)
	addTarget := func(sessionID string) {
		id := strings.TrimSpace(sessionID)
		if id != "" {
			targets[id] = struct{}{}
		}
	}
	addTarget(envelopeSessionID)
	addTarget(cp.ToSessionID)
	addTarget(cp.FromSessionID)

	// Project broadcasts (empty ToSessionID) also project into all known sessions in the project.
	if cp.ToSessionID == "" && cp.ProjectID != "" {
		for sid, sess := range ps.sessions {
			if strings.TrimSpace(sess.ProjectID) == cp.ProjectID {
				addTarget(sid)
			}
		}
		for sid, pres := range ps.peerPresences {
			if strings.TrimSpace(pres.ProjectID) == cp.ProjectID {
				addTarget(sid)
			}
		}
	}

	trimmedEnvSID := strings.TrimSpace(envelopeSessionID)
	for targetSID := range targets {
		_, isActive := ps.sessions[targetSID]
		_, hasTL := ps.timelines[targetSID]
		if !isActive && !hasTL {
			// Prevent creating ghost timelines for archived/deleted sibling sessions
			// during peer message hydration or cross-session events; allow creating a
			// timeline only for an explicitly addressed envelope session before any
			// active session catalog is hydrated.
			if len(ps.sessions) > 0 || trimmedEnvSID == "" || targetSID != trimmedEnvSID {
				continue
			}
		}
		tl := ps.ensureTimeline(targetSID)
		upsertPeerMessage(tl, cp, sortNow)
		ps.bumpSessionRev(targetSID)
		if affected != nil {
			affected[targetSID] = struct{}{}
		}
	}
}

func peerMessageLess(a, b protocol.PeerMessage) bool {
	if !a.CreatedAt.Equal(b.CreatedAt) {
		return a.CreatedAt.Before(b.CreatedAt)
	}
	if a.DeliveredSeq != b.DeliveredSeq {
		return a.DeliveredSeq < b.DeliveredSeq
	}
	return a.ID < b.ID
}

func mergePeerMessageUpdate(existing, incoming protocol.PeerMessage) protocol.PeerMessage {
	merged := clonePeerMessage(incoming)
	if merged.DeliveredSeq == 0 && existing.DeliveredSeq > 0 {
		merged.DeliveredSeq = existing.DeliveredSeq
	}
	if merged.CreatedAt.IsZero() && !existing.CreatedAt.IsZero() {
		merged.CreatedAt = existing.CreatedAt
	}
	if strings.TrimSpace(merged.ProjectID) == "" {
		merged.ProjectID = existing.ProjectID
	}
	if strings.TrimSpace(merged.FromSessionID) == "" {
		merged.FromSessionID = existing.FromSessionID
	}
	if strings.TrimSpace(merged.FromTitle) == "" {
		merged.FromTitle = existing.FromTitle
	}
	if merged.FromHarness == "" {
		merged.FromHarness = existing.FromHarness
	}
	if strings.TrimSpace(merged.FromBranch) == "" {
		merged.FromBranch = existing.FromBranch
	}
	if strings.TrimSpace(merged.ToSessionID) == "" {
		merged.ToSessionID = existing.ToSessionID
	}
	if strings.TrimSpace(merged.ToTitle) == "" {
		merged.ToTitle = existing.ToTitle
	}
	if merged.ToHarness == "" {
		merged.ToHarness = existing.ToHarness
	}
	if strings.TrimSpace(merged.ToBranch) == "" {
		merged.ToBranch = existing.ToBranch
	}
	if !merged.Kind.Valid() && existing.Kind.Valid() {
		merged.Kind = existing.Kind
	}
	if strings.TrimSpace(merged.ReplyToID) == "" {
		merged.ReplyToID = existing.ReplyToID
	}
	if strings.TrimSpace(merged.Body) == "" {
		merged.Body = existing.Body
	}
	if len(merged.Artifacts) == 0 && len(existing.Artifacts) > 0 {
		merged.Artifacts = slices.Clone(existing.Artifacts)
	}
	if merged.HopDepth == 0 && existing.HopDepth > 0 {
		merged.HopDepth = existing.HopDepth
	}
	if merged.ReadAt == nil && existing.ReadAt != nil {
		ts := *existing.ReadAt
		merged.ReadAt = &ts
	}
	return merged
}

func upsertPeerMessage(tl *SessionTimeline, msg protocol.PeerMessage, sortNow bool) {
	cp := clonePeerMessage(msg)
	if cp.ID != "" {
		for i := len(tl.PeerMessages) - 1; i >= 0; i-- {
			if tl.PeerMessages[i].ID == cp.ID {
				tl.PeerMessages[i] = mergePeerMessageUpdate(tl.PeerMessages[i], cp)
				if sortNow {
					sortPeerMessages(tl.PeerMessages)
				}
				return
			}
		}
	}
	n := len(tl.PeerMessages)
	tl.PeerMessages = append(tl.PeerMessages, cp)
	if sortNow && n > 0 && peerMessageLess(cp, tl.PeerMessages[n-1]) {
		sortPeerMessages(tl.PeerMessages)
	}
}

func sortPeerMessages(list []protocol.PeerMessage) {
	if len(list) <= 1 {
		return
	}
	sort.SliceStable(list, func(i, j int) bool {
		return peerMessageLess(list[i], list[j])
	})
}

func (ps *projectionStore) setPeerPresences(projectID string, peers []protocol.PeerPresence) {
	projID := strings.TrimSpace(projectID)
	if projID != "" {
		for sid, existing := range ps.peerPresences {
			if strings.TrimSpace(existing.ProjectID) == projID {
				delete(ps.peerPresences, sid)
				ps.bumpSessionRev(sid)
			}
		}
	}
	for _, peer := range peers {
		psid := strings.TrimSpace(peer.SessionID)
		if psid == "" {
			continue
		}
		cp := clonePeerPresence(peer)
		cp.SessionID = psid
		if strings.TrimSpace(cp.ProjectID) == "" {
			cp.ProjectID = projID
		}
		ps.peerPresences[psid] = cp
		ps.bumpSessionRev(psid)
	}
	if projID != "" {
		ps.bumpProjectSessionsRev(projID)
	}
}

func (ps *projectionStore) setPeerOverlaps(projectID string, overlaps []protocol.FileOverlap) {
	projID := strings.TrimSpace(projectID)
	if projID == "" {
		return
	}
	for _, prev := range ps.peerOverlaps[projID] {
		for _, sid := range prev.SessionIDs {
			ps.bumpSessionRev(sid)
		}
	}
	if len(overlaps) == 0 {
		delete(ps.peerOverlaps, projID)
		ps.bumpProjectSessionsRev(projID)
		return
	}
	cloned := make([]protocol.FileOverlap, len(overlaps))
	for i, ov := range overlaps {
		cp := cloneFileOverlap(ov)
		if strings.TrimSpace(cp.ProjectID) == "" {
			cp.ProjectID = projID
		}
		for _, sid := range cp.SessionIDs {
			ps.bumpSessionRev(sid)
		}
		cloned[i] = cp
	}
	sortFileOverlaps(cloned)
	ps.peerOverlaps[projID] = cloned
	ps.bumpProjectSessionsRev(projID)
}

func (ps *projectionStore) projectBelongsToHost(projectID, hostID string) bool {
	pid := strings.TrimSpace(projectID)
	hid := strings.TrimSpace(hostID)
	if pid == "" || hid == "" {
		return false
	}
	if owner := strings.TrimSpace(ps.projectHosts[pid]); owner != "" {
		return owner == hid
	}
	if pr, ok := ps.projects[pid]; ok {
		return strings.TrimSpace(pr.HostID) == hid
	}
	return false
}

func (ps *projectionStore) setPeerPolicy(hostID, projectID string, policy protocol.PeerPolicy) {
	projKey := strings.TrimSpace(projectID)
	hostKey := strings.TrimSpace(hostID)
	if projKey == "" {
		if hostKey == "" {
			return
		}
		ps.peerPolicies[hostKey] = policy
		for pid := range ps.projects {
			if ps.projectBelongsToHost(pid, hostKey) && !ps.peerPolicyExplicit[pid] {
				if _, exists := ps.peerPolicies[pid]; exists {
					ps.peerPolicies[pid] = policy
				}
			}
		}
		for pid, owner := range ps.projectHosts {
			if owner == hostKey && !ps.peerPolicyExplicit[pid] {
				if _, exists := ps.peerPolicies[pid]; exists {
					ps.peerPolicies[pid] = policy
				}
			}
		}
		return
	}
	ps.peerPolicies[projKey] = policy
	ps.peerPolicyExplicit[projKey] = true
}

func (ps *projectionStore) setQueriedPeerPolicy(hostID, projectID string, policy protocol.PeerPolicy, inherited bool) {
	projKey := strings.TrimSpace(projectID)
	if projKey == "" {
		ps.setPeerPolicy(hostID, "", policy)
		return
	}
	ps.peerPolicies[projKey] = policy
	ps.peerPolicyExplicit[projKey] = !inherited
}

func (ps *projectionStore) setListedPeerPolicy(hostID, projectID string, policy protocol.PeerPolicy) {
	projKey := strings.TrimSpace(projectID)
	hostKey := strings.TrimSpace(hostID)
	if projKey == "" {
		ps.setPeerPolicy(hostKey, "", policy)
		return
	}
	ps.peerPolicies[projKey] = policy
	if hostKey != "" {
		if hostPol, ok := ps.peerPolicies[hostKey]; ok && policy != hostPol {
			ps.peerPolicyExplicit[projKey] = true
		}
	}
}

func (ps *projectionStore) cleanupProjectPeerState(projectID string) {
	projID := strings.TrimSpace(projectID)
	if projID == "" {
		return
	}
	delete(ps.peerOverlaps, projID)
	delete(ps.peerPolicies, projID)
	delete(ps.peerPolicyExplicit, projID)
	for sid, pres := range ps.peerPresences {
		if strings.TrimSpace(pres.ProjectID) == projID {
			delete(ps.peerPresences, sid)
			ps.bumpSessionRev(sid)
		}
	}
	ps.bumpProjectSessionsRev(projID)
}

func (ps *projectionStore) cleanupSessionPeerState(sessionID string) {
	sid := strings.TrimSpace(sessionID)
	if sid == "" {
		return
	}
	delete(ps.peerPresences, sid)
	for projID, list := range ps.peerOverlaps {
		updated := make([]protocol.FileOverlap, 0, len(list))
		changed := false
		for _, ov := range list {
			idx := slices.Index(ov.SessionIDs, sid)
			if idx < 0 {
				updated = append(updated, ov)
				continue
			}
			changed = true
			cp := cloneFileOverlap(ov)
			origLen := len(cp.SessionIDs)
			cp.SessionIDs = slices.Delete(cp.SessionIDs, idx, idx+1)
			if len(cp.SessionTitles) == origLen && idx < len(cp.SessionTitles) {
				cp.SessionTitles = slices.Delete(cp.SessionTitles, idx, idx+1)
			}
			if len(cp.Branches) == origLen && idx < len(cp.Branches) {
				cp.Branches = slices.Delete(cp.Branches, idx, idx+1)
			}
			for _, remSID := range cp.SessionIDs {
				ps.bumpSessionRev(remSID)
			}
			if len(cp.SessionIDs) >= 2 {
				updated = append(updated, cp)
			}
		}
		if !changed {
			continue
		}
		if len(updated) == 0 {
			delete(ps.peerOverlaps, projID)
		} else {
			sortFileOverlaps(updated)
			ps.peerOverlaps[projID] = updated
		}
		ps.bumpProjectSessionsRev(projID)
	}
}

func sortFileOverlaps(list []protocol.FileOverlap) {
	if len(list) <= 1 {
		return
	}
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].FilePath != list[j].FilePath {
			return list[i].FilePath < list[j].FilePath
		}
		if list[i].ProjectID != list[j].ProjectID {
			return list[i].ProjectID < list[j].ProjectID
		}
		if !list[i].DetectedAt.Equal(list[j].DetectedAt) {
			return list[i].DetectedAt.Before(list[j].DetectedAt)
		}
		return strings.Join(list[i].SessionIDs, ",") < strings.Join(list[j].SessionIDs, ",")
	})
}

func (ps *projectionStore) findApprovalByID(sessionID, approvalID string) (*protocol.ApprovalRequest, string) {
	if approvalID == "" {
		return nil, ""
	}
	if sessionID != "" {
		if list, ok := ps.approvals[sessionID]; ok {
			for i := range list {
				if list[i].ApprovalID == approvalID {
					cp := cloneApprovalRequest(list[i])
					return &cp, sessionID
				}
			}
		}
	}
	for sid, list := range ps.approvals {
		for i := range list {
			if list[i].ApprovalID == approvalID {
				cp := cloneApprovalRequest(list[i])
				return &cp, sid
			}
		}
	}
	return nil, ""
}

func normalizeApprovalDecision(raw protocol.ApprovalDecision) string {
	switch strings.ToLower(strings.TrimSpace(string(raw))) {
	case "approve_once", "allow_once", "allowed_once", "once":
		return ApprovalDecisionAllowedOnce
	case "approve_session", "allow_session", "allowed_session", "session":
		return ApprovalDecisionAllowedSession
	case "deny", "denied", "reject", "rejected":
		return ApprovalDecisionDenied
	default:
		return ""
	}
}

func extractInputFilePaths(raw json.RawMessage) []string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil
	}
	var obj map[string]any
	if err := json.Unmarshal(trimmed, &obj); err != nil {
		return nil
	}
	var out []string
	for _, key := range []string{"path", "file_path", "filePath", "Path", "target_file", "TargetFile"} {
		if val, ok := obj[key]; ok {
			if s, ok := val.(string); ok {
				if norm := normalizeActivityPathKey(s); norm != "" {
					out = append(out, norm)
				}
			}
		}
	}
	return out
}

func toolCallMatchesApprovalRequest(tc ToolCallState, req *protocol.ApprovalRequest) bool {
	if req == nil {
		return false
	}
	if reqCmd := strings.TrimSpace(req.Command); reqCmd != "" {
		if tcCmd := ExtractCommandFromInput(tc.Input); tcCmd != "" && tcCmd == reqCmd {
			return true
		}
		if strings.TrimSpace(tc.Name) == reqCmd {
			return true
		}
	}

	var reqPaths map[string]struct{}
	addReqPath := func(raw string) {
		norm := normalizeActivityPathKey(raw)
		if norm == "" {
			return
		}
		if reqPaths == nil {
			reqPaths = make(map[string]struct{}, 2)
		}
		reqPaths[norm] = struct{}{}
	}
	addReqPath(req.FilePath)
	for _, fp := range req.FilePaths {
		addReqPath(fp)
	}
	if len(reqPaths) > 0 {
		for _, loc := range tc.Locations {
			if norm := normalizeActivityPathKey(loc.Path); norm != "" {
				if _, ok := reqPaths[norm]; ok {
					return true
				}
			}
		}
		for _, norm := range extractInputFilePaths(tc.Input) {
			if _, ok := reqPaths[norm]; ok {
				return true
			}
		}
	}
	return false
}

func attachApprovalDecisionToToolCall(tl *SessionTimeline, req *protocol.ApprovalRequest, decision string) bool {
	if tl == nil || decision == "" || len(tl.ToolCalls) == 0 {
		return false
	}
	reqTurnID := ""
	if req != nil {
		reqTurnID = strings.TrimSpace(req.TurnID)
	}
	// 1. Exact ToolCallID match when carried by ApprovalRequest (turn-scoped).
	if req != nil {
		if tcID := strings.TrimSpace(req.ToolCallID); tcID != "" {
			if idx := findToolCallIndexReverse(tl.ToolCalls, tcID, reqTurnID); idx >= 0 {
				tl.ToolCalls[idx].ApprovalDecision = decision
				return true
			}
		}
	}

	// 2. Match by command or file path (preferring active tool calls in the same turn).
	if req != nil {
		activeMatchIdx := -1
		anyMatchIdx := -1
		for i := len(tl.ToolCalls) - 1; i >= 0; i-- {
			tc := tl.ToolCalls[i]
			tcTurnID := strings.TrimSpace(tc.TurnID)
			if reqTurnID != "" && tcTurnID != "" && tcTurnID != reqTurnID {
				continue
			}
			if !toolCallMatchesApprovalRequest(tc, req) {
				continue
			}
			if IsToolCallActive(tc.Status) {
				if reqTurnID == "" || tcTurnID == reqTurnID {
					tl.ToolCalls[i].ApprovalDecision = decision
					return true
				}
				if activeMatchIdx < 0 {
					activeMatchIdx = i
				}
			}
			if anyMatchIdx < 0 {
				anyMatchIdx = i
			}
		}
		if activeMatchIdx >= 0 {
			tl.ToolCalls[activeMatchIdx].ApprovalDecision = decision
			return true
		}
		if anyMatchIdx >= 0 {
			tl.ToolCalls[anyMatchIdx].ApprovalDecision = decision
			return true
		}
	}

	// 3. Fallback: most recent active tool call, strictly scoped to req.TurnID when non-empty.
	fallbackTurnIdx := -1
	fallbackUnsetIdx := -1
	fallbackAnyActiveIdx := -1
	for i := len(tl.ToolCalls) - 1; i >= 0; i-- {
		tc := tl.ToolCalls[i]
		if !IsToolCallActive(tc.Status) {
			continue
		}
		tcTurnID := strings.TrimSpace(tc.TurnID)
		if reqTurnID != "" {
			if tcTurnID != reqTurnID {
				continue
			}
			if tc.ApprovalDecision == "" {
				tl.ToolCalls[i].ApprovalDecision = decision
				return true
			}
			if fallbackTurnIdx < 0 {
				fallbackTurnIdx = i
			}
			continue
		}
		if fallbackAnyActiveIdx < 0 {
			fallbackAnyActiveIdx = i
		}
		if tc.ApprovalDecision == "" && fallbackUnsetIdx < 0 {
			fallbackUnsetIdx = i
		}
	}
	if reqTurnID != "" {
		if fallbackTurnIdx >= 0 {
			tl.ToolCalls[fallbackTurnIdx].ApprovalDecision = decision
			return true
		}
		return false
	}
	for _, idx := range []int{fallbackUnsetIdx, fallbackAnyActiveIdx} {
		if idx >= 0 {
			tl.ToolCalls[idx].ApprovalDecision = decision
			return true
		}
	}
	return false
}

func (ps *projectionStore) removeApprovalByID(sessionID, approvalID string) {
	if approvalID == "" {
		return
	}
	if sessionID != "" {
		if list, ok := ps.approvals[sessionID]; ok {
			idx := slices.IndexFunc(list, func(a protocol.ApprovalRequest) bool {
				return a.ApprovalID == approvalID
			})
			if idx >= 0 {
				list = slices.Delete(list, idx, idx+1)
				if len(list) == 0 {
					delete(ps.approvals, sessionID)
					delete(ps.approvalHosts, sessionID)
				} else {
					ps.approvals[sessionID] = list
				}
				ps.bumpSessionRev(sessionID)
				return
			}
		}
	}
	for sid, list := range ps.approvals {
		idx := slices.IndexFunc(list, func(a protocol.ApprovalRequest) bool {
			return a.ApprovalID == approvalID
		})
		if idx >= 0 {
			list = slices.Delete(list, idx, idx+1)
			if len(list) == 0 {
				delete(ps.approvals, sid)
				delete(ps.approvalHosts, sid)
			} else {
				ps.approvals[sid] = list
			}
			ps.bumpSessionRev(sid)
			return
		}
	}
}

func (ps *projectionStore) nextStatusAfterClearingWaitingApproval(sessionID, cancelNote string) protocol.SessionStatus {
	tl := ps.timelines[sessionID]
	if cancelNote == "daemon_shutdown" {
		return protocol.SessionStopped
	}
	if tl != nil && tl.LastError != nil {
		return protocol.SessionError
	}
	if tl != nil {
		latestTurn := resolveLatestTimelineTurn(tl)
		if latestTurn.turnID != "" {
			if ts, ok := tl.Turns[latestTurn.turnID]; ok && ts.Completed {
				if strings.EqualFold(strings.TrimSpace(ts.StopReason), "error") {
					return protocol.SessionError
				}
				return protocol.SessionIdle
			}
		}
	}
	if cancelNote != "" {
		return protocol.SessionIdle
	}
	switch ps.sessionLatestStatus[sessionID] {
	case protocol.SessionStopped:
		return protocol.SessionStopped
	case protocol.SessionError:
		return protocol.SessionError
	case protocol.SessionIdle:
		return protocol.SessionIdle
	}
	return protocol.SessionRunning
}

func (ps *projectionStore) syncSessionApprovalState(sessionID string) {
	s, ok := ps.sessions[sessionID]
	if !ok {
		return
	}
	count := len(ps.approvals[sessionID])
	s.UnreadApprovals = count
	statusChanged := false
	if count > 0 {
		s.Status = protocol.SessionWaitingApproval
		statusChanged = true
	} else if s.Status == protocol.SessionWaitingApproval {
		s.Status = ps.nextStatusAfterClearingWaitingApproval(sessionID, "")
		statusChanged = true
	}
	ps.sessions[sessionID] = s
	if statusChanged && (ps.sessionLatestStatus[sessionID] != "" || count > 0) {
		ps.sessionLatestStatus[sessionID] = s.Status
	}
	ps.bumpSessionRev(sessionID)
}

func (ps *projectionStore) replaceApprovalsForSession(hostID, sessionID string, list []protocol.ApprovalRequest) {
	if sessionID == "" {
		return
	}
	if len(list) == 0 {
		delete(ps.approvals, sessionID)
		delete(ps.approvalHosts, sessionID)
	} else {
		cloned := make([]protocol.ApprovalRequest, 0, len(list))
		for _, req := range list {
			cp := cloneApprovalRequest(req)
			if cp.SessionID == "" {
				cp.SessionID = sessionID
			}
			cloned = append(cloned, cp)
		}
		ps.approvals[sessionID] = cloned
		if hostID != "" {
			ps.approvalHosts[sessionID] = hostID
		} else if sess, ok := ps.sessions[sessionID]; ok && sess.HostID != "" {
			ps.approvalHosts[sessionID] = sess.HostID
		}
	}
	watermark := ps.sessionLastProjectedSeq[sessionID]
	if sess, ok := ps.sessions[sessionID]; ok && sess.LastSeq > watermark {
		watermark = sess.LastSeq
	}
	if watermark > ps.sessionAuthoritativeApprovalsSeq[sessionID] {
		ps.sessionAuthoritativeApprovalsSeq[sessionID] = watermark
	}
	ps.bumpSessionRev(sessionID)
	ps.syncSessionApprovalState(sessionID)
}

func (ps *projectionStore) replaceApprovalsForHost(hostID string, list []protocol.ApprovalRequest) {
	for sid := range ps.approvals {
		sess, hasSess := ps.sessions[sid]
		if ps.approvalHosts[sid] == hostID || (hasSess && sess.HostID == hostID) {
			delete(ps.approvals, sid)
			delete(ps.approvalHosts, sid)
			ps.bumpSessionRev(sid)
		}
	}
	for sid, owner := range ps.approvalHosts {
		if owner == hostID {
			delete(ps.approvalHosts, sid)
		}
	}

	for _, req := range list {
		if req.SessionID == "" {
			continue
		}
		cp := cloneApprovalRequest(req)
		cur := ps.approvals[cp.SessionID]
		if cp.ApprovalID != "" {
			if idx := slices.IndexFunc(cur, func(existing protocol.ApprovalRequest) bool {
				return existing.ApprovalID == cp.ApprovalID
			}); idx >= 0 {
				cur[idx] = cp
				ps.approvals[cp.SessionID] = cur
				if hostID != "" {
					ps.approvalHosts[cp.SessionID] = hostID
				}
				ps.bumpSessionRev(cp.SessionID)
				continue
			}
		}
		ps.approvals[cp.SessionID] = append(cur, cp)
		if hostID != "" {
			ps.approvalHosts[cp.SessionID] = hostID
		}
		ps.bumpSessionRev(cp.SessionID)
	}

	for sid, sess := range ps.sessions {
		if sess.HostID == hostID || ps.approvalHosts[sid] == hostID {
			watermark := max(sess.LastSeq, ps.sessionLastProjectedSeq[sid])
			if watermark > ps.sessionAuthoritativeApprovalsSeq[sid] {
				ps.sessionAuthoritativeApprovalsSeq[sid] = watermark
			}
			ps.syncSessionApprovalState(sid)
		}
	}
}

func (ps *projectionStore) touchSession(
	sessionID, hostID string,
	seq uint64,
	ts time.Time,
	evType protocol.EventType,
	mutate func(*protocol.Session),
) {
	sess, ok := ps.sessions[sessionID]
	if !ok {
		initialStatus := protocol.SessionIdle
		switch evType {
		case protocol.EventMessageDelta, protocol.EventThoughtDelta, protocol.EventToolCallStarted:
			initialStatus = protocol.SessionRunning
		}
		ps.sessionSyntheticPlaceholder[sessionID] = true
		if !ps.sessionBackfilled[sessionID] && !ps.sessionSawCreate[sessionID] && seq > 1 {
			ps.sessionMissingHistory[sessionID] = true
		}
		sess = protocol.Session{
			ID:        sessionID,
			HostID:    hostID,
			Status:    initialStatus,
			CreatedAt: ts,
			UpdatedAt: ts,
		}
	}
	if trimmedHostID := strings.TrimSpace(hostID); trimmedHostID != "" {
		sess.HostID = trimmedHostID
	}
	if seq > sess.LastSeq {
		sess.LastSeq = seq
	}
	if !ts.IsZero() && (sess.UpdatedAt.IsZero() || (protocol.EventAdvancesSessionActivity(evType) && ts.After(sess.UpdatedAt))) {
		sess.UpdatedAt = ts
	}
	if mutate != nil {
		mutate(&sess)
	}
	ps.sessions[sessionID] = sess
	ps.removeArchivedTimelineTracking(sessionID)
	ps.bumpSessionRev(sessionID)
}

func (ps *projectionStore) diffForWorktreeLocked(worktreeID string) (protocol.DiffUpdatedPayload, bool) {
	wtID := strings.TrimSpace(worktreeID)
	if wtID == "" {
		return protocol.DiffUpdatedPayload{}, false
	}
	if d, ok := ps.diffs[wtID]; ok {
		return d, true
	}
	for _, d := range ps.diffs {
		if d.WorktreeID == wtID {
			return d, true
		}
	}
	return protocol.DiffUpdatedPayload{}, false
}

func (ps *projectionStore) sortedProjectsLocked() []protocol.Project {
	projects := make([]protocol.Project, 0, len(ps.projects))
	for _, p := range ps.projects {
		projects = append(projects, p)
	}
	SortProjectsForDisplay(projects)
	return projects
}

func (ps *projectionStore) snapshot(hosts []HostState) StateSnapshot {
	snap, _ := ps.snapshotDelta(hosts, nil)
	return snap
}

func (ps *projectionStore) snapshotDelta(hosts []HostState, knownSessionRevs map[string]uint64) (StateSnapshot, map[string]uint64) {
	full := knownSessionRevs == nil

	clonedHosts := make([]HostState, len(hosts))
	for i, hs := range hosts {
		clonedHosts[i] = cloneHostState(hs)
	}

	projects := ps.sortedProjectsLocked()

	worktrees := make(map[string][]protocol.WorktreeInfo, len(ps.worktrees))
	for pid, list := range ps.worktrees {
		worktrees[pid] = cloneNonNilSlice(list)
	}

	branches := make(map[string][]protocol.BranchRef, len(ps.branches))
	for pid, list := range ps.branches {
		branches[pid] = cloneNonNilSlice(list)
	}

	var worktreeFiles map[string][]string
	if full {
		worktreeFiles = make(map[string][]string, len(ps.worktreeFiles))
		for k, files := range ps.worktreeFiles {
			worktreeFiles[k] = cloneNonNilSlice(files)
		}
	} else {
		worktreeFiles = make(map[string][]string)
	}

	sessions := make(map[string]protocol.Session, len(ps.sessions))
	for sid, s := range ps.sessions {
		sessions[sid] = cloneSession(s)
	}

	var sessionCommands map[string][]protocol.SlashCommand
	if full {
		sessionCommands = make(map[string][]protocol.SlashCommand, len(ps.sessionCommands))
		for sid, cmds := range ps.sessionCommands {
			sessionCommands[sid] = cloneSlashCommands(cmds)
		}
	} else {
		sessionCommands = make(map[string][]protocol.SlashCommand)
	}

	currentRevs := make(map[string]uint64, max(len(ps.sessionRev), len(ps.timelines)))
	for sid, rev := range ps.sessionRev {
		if rev > 0 {
			currentRevs[sid] = rev
		}
	}
	for sid := range ps.sessions {
		if currentRevs[sid] == 0 {
			currentRevs[sid] = 1
		}
	}
	for sid := range ps.timelines {
		if currentRevs[sid] == 0 {
			currentRevs[sid] = 1
		}
	}

	var (
		changedSessions  map[string]bool
		changedWorktrees map[string]bool
		sessionWorktrees map[string]bool
	)
	if !full {
		changedSessions = make(map[string]bool, len(currentRevs))
		changedWorktrees = make(map[string]bool)
		sessionWorktrees = make(map[string]bool, len(ps.sessions))
		for sid, rev := range currentRevs {
			if knownSessionRevs[sid] != rev {
				changedSessions[sid] = true
			}
		}
		for sid, sess := range ps.sessions {
			if wtID := strings.TrimSpace(sess.WorktreeID); wtID != "" {
				sessionWorktrees[wtID] = true
				if changedSessions[sid] {
					changedWorktrees[wtID] = true
				}
			}
		}
	}

	var timelines map[string]*SessionTimeline
	if full {
		timelines = make(map[string]*SessionTimeline, len(ps.timelines))
		for sid, tl := range ps.timelines {
			if tl == nil {
				continue
			}
			timelines[sid] = ps.cloneTimeline(sid, tl)
		}
	} else {
		timelines = make(map[string]*SessionTimeline, len(changedSessions))
		for sid := range changedSessions {
			tl := ps.timelines[sid]
			if tl == nil {
				continue
			}
			timelines[sid] = ps.cloneTimeline(sid, tl)
		}
	}

	var diffs map[string]protocol.DiffUpdatedPayload
	if full {
		diffs = make(map[string]protocol.DiffUpdatedPayload, len(ps.diffs))
		for k, d := range ps.diffs {
			diffs[k] = cloneDiffPayload(d)
		}
	} else {
		diffs = make(map[string]protocol.DiffUpdatedPayload, len(changedSessions)+len(changedWorktrees))
		for k, d := range ps.diffs {
			if changedSessions[k] {
				diffs[k] = cloneDiffPayload(d)
				continue
			}
			_, isSess := ps.sessions[k]
			_, isTL := ps.timelines[k]
			if (isSess || isTL) && d.WorktreeID != k {
				continue
			}
			if changedWorktrees[k] || !sessionWorktrees[k] {
				diffs[k] = cloneDiffPayload(d)
			}
		}
	}

	plans := make(map[string][]protocol.PlanStep, len(ps.plans))
	for sid, steps := range ps.plans {
		plans[sid] = cloneNonNilSlice(steps)
	}

	approvals := make(map[string][]protocol.ApprovalRequest, len(ps.approvals))
	for sid, list := range ps.approvals {
		cp := make([]protocol.ApprovalRequest, len(list))
		for i, a := range list {
			cp[i] = cloneApprovalRequest(a)
		}
		approvals[sid] = cp
	}

	peerOverlaps := make(map[string][]protocol.FileOverlap, len(ps.peerOverlaps))
	for pid, list := range ps.peerOverlaps {
		peerOverlaps[pid] = cloneFileOverlaps(list)
	}

	peerPresences := make(map[string]protocol.PeerPresence, len(ps.peerPresences))
	for sid, pres := range ps.peerPresences {
		peerPresences[sid] = clonePeerPresence(pres)
	}

	peerPolicies := make(map[string]protocol.PeerPolicy, len(ps.peerPolicies))
	for k, pol := range ps.peerPolicies {
		peerPolicies[k] = pol
	}

	return StateSnapshot{
		Hosts:           clonedHosts,
		Projects:        projects,
		Worktrees:       worktrees,
		Branches:        branches,
		WorktreeFiles:   worktreeFiles,
		Sessions:        sessions,
		SessionCommands: sessionCommands,
		Timelines:       timelines,
		Diffs:           diffs,
		Plans:           plans,
		Approvals:       approvals,
		PeerOverlaps:    peerOverlaps,
		PeerPresences:   peerPresences,
		PeerPolicies:    peerPolicies,
	}, currentRevs
}

func extractLightweightWorkingHints(tl *SessionTimeline) (turns map[string]TurnSummary, toolCalls []ToolCallState) {
	if tl == nil {
		return nil, nil
	}
	var bestTurnID string
	var bestStart time.Time
	for tid, turn := range tl.Turns {
		if turn.Completed || turn.StartedAt.IsZero() {
			continue
		}
		if bestStart.IsZero() || turn.StartedAt.After(bestStart) {
			bestTurnID = tid
			bestStart = turn.StartedAt
		}
	}
	if !bestStart.IsZero() {
		return map[string]TurnSummary{
			bestTurnID: {
				TurnID:    bestTurnID,
				StartedAt: bestStart,
				Completed: false,
			},
		}, nil
	}
	var earliestTC *ToolCallState
	for i := range tl.ToolCalls {
		tc := &tl.ToolCalls[i]
		if !IsToolCallActive(tc.Status) || tc.Timestamp.IsZero() {
			continue
		}
		if earliestTC == nil || tc.Timestamp.Before(earliestTC.Timestamp) {
			earliestTC = tc
		}
	}
	if earliestTC != nil {
		return nil, []ToolCallState{{
			ToolCallID: earliestTC.ToolCallID,
			Status:     earliestTC.Status,
			Timestamp:  earliestTC.Timestamp,
		}}
	}
	return nil, nil
}

func timelineHasSubagentCandidate(tl *SessionTimeline) bool {
	if tl == nil {
		return false
	}
	if tl.ActivitySummary != nil && tl.ActivitySummary.SubagentCount > 0 {
		return true
	}
	for i := range tl.WorkLog {
		wl := &tl.WorkLog[i]
		if wl.Subagent != nil || strings.EqualFold(strings.TrimSpace(wl.Kind), "subagent") {
			return true
		}
	}
	for i := range tl.ToolCalls {
		tc := &tl.ToolCalls[i]
		if ClassifyActivityCategory(tc.Kind, tc.Name) == ActivityCategorySubagent {
			return true
		}
	}
	return false
}

func (ps *projectionStore) extractLightweightSubagentContext(
	sid string,
	tl *SessionTimeline,
	baseTurns map[string]TurnSummary,
) (subSummary *ActivitySummary, turns map[string]TurnSummary, latestAnchor *TimelineMessage) {
	if !timelineHasSubagentCandidate(tl) {
		return nil, baseTurns, nil
	}
	fullSum := ps.cachedActivitySummary(sid, tl)
	if fullSum == nil || len(fullSum.Items) == 0 {
		return nil, baseTurns, nil
	}
	var compactItems []ActivityItem
	for _, it := range fullSum.Items {
		if it.Category != ActivityCategorySubagent {
			continue
		}
		ci := ActivityItem{
			ID:       it.ID,
			TurnID:   it.TurnID,
			Seq:      it.Seq,
			Category: it.Category,
			Kind:     it.Kind,
			Name:     it.Name,
			Title:    it.Title,
			Summary:  it.Summary,
			Status:   it.Status,
			Active:   it.Active,
		}
		if it.Collab != nil {
			cc := &SubagentCollab{
				Kind:           it.Collab.Kind,
				ChildSessionID: it.Collab.ChildSessionID,
				Role:           it.Collab.Role,
				Harness:        it.Collab.Harness,
				DisplayName:    it.Collab.DisplayName,
				ModelDisplay:   it.Collab.ModelDisplay,
				ModelRaw:       it.Collab.ModelRaw,
				Effort:         it.Collab.Effort,
				Ephemeral:      it.Collab.Ephemeral,
				Phase:          it.Collab.Phase,
				Summary:        it.Collab.Summary,
			}
			if n := len(it.Collab.Updates); n > 0 {
				cc.Updates = []CollabUpdate{it.Collab.Updates[n-1]}
			}
			ci.Collab = cc
		}
		compactItems = append(compactItems, ci)
	}
	if len(compactItems) == 0 {
		return nil, baseTurns, nil
	}

	turns = baseTurns
	addTurnSummary := func(tid string) {
		tid = strings.TrimSpace(tid)
		if tid == "" || len(tl.Turns) == 0 {
			return
		}
		ts, ok := tl.Turns[tid]
		if !ok {
			return
		}
		if turns == nil {
			turns = make(map[string]TurnSummary, 2)
		}
		if _, exists := turns[tid]; !exists {
			turns[tid] = TurnSummary{
				TurnID:    ts.TurnID,
				StartedAt: ts.StartedAt,
				Completed: ts.Completed,
			}
		}
	}
	for _, ci := range compactItems {
		addTurnSummary(ci.TurnID)
	}
	latestTurn := resolveLatestTimelineTurn(tl)
	if latestTurn.turnID != "" {
		addTurnSummary(latestTurn.turnID)
		latestAnchor = &TimelineMessage{
			TurnID:  latestTurn.turnID,
			Seq:     latestTurn.minSeq,
			LastSeq: latestTurn.maxSeq,
		}
	}

	return &ActivitySummary{
		SubagentCount: len(compactItems),
		TotalCount:    len(compactItems),
		Items:         compactItems,
	}, turns, latestAnchor
}

func (ps *projectionStore) lightweightSnapshotForGrouping(hosts []HostState, mode SidebarGroupMode) StateSnapshot {
	lightHosts := make([]HostState, len(hosts))
	for i, hs := range hosts {
		lightHosts[i] = HostState{
			Host: protocol.HostInfo{
				ID:   hs.Host.ID,
				Name: hs.Host.Name,
				Mode: hs.Host.Mode,
			},
			ActiveMode: hs.ActiveMode,
		}
	}
	projects := ps.sortedProjectsLocked()
	sessions := make(map[string]protocol.Session, len(ps.sessions))
	for sid, s := range ps.sessions {
		sessions[sid] = cloneSession(s)
	}

	var approvals map[string][]protocol.ApprovalRequest
	var timelines map[string]*SessionTimeline
	if mode == SidebarGroupAttention || mode == SidebarGroupStatus {
		if len(ps.approvals) > 0 {
			approvals = make(map[string][]protocol.ApprovalRequest, len(ps.approvals))
			for sid, list := range ps.approvals {
				if len(list) > 0 {
					cp := make([]protocol.ApprovalRequest, len(list))
					for i, a := range list {
						cp[i] = protocol.ApprovalRequest{
							ApprovalID: a.ApprovalID,
							SessionID:  a.SessionID,
							CreatedAt:  a.CreatedAt,
						}
					}
					approvals[sid] = cp
				}
			}
		}
		for sid, sess := range ps.sessions {
			if sess.Archived {
				continue
			}
			tl := ps.timelines[sid]
			if tl == nil {
				continue
			}
			canRun := sess.Status != protocol.SessionWaitingApproval &&
				sess.Status != protocol.SessionError &&
				sess.Status != protocol.SessionStopped
			needStreamSentinel := canRun &&
				sess.Status != protocol.SessionRunning &&
				ps.isSessionEffectivelyRunningLocked(sid, sess, tl)
			var turns map[string]TurnSummary
			var toolCalls []ToolCallState
			if canRun && (sess.Status == protocol.SessionRunning || needStreamSentinel) {
				if !ps.isSessionTimelineIncompleteLocked(sid) || sess.Status == protocol.SessionRunning {
					turns, toolCalls = extractLightweightWorkingHints(tl)
				}
			}
			subSummary, mergedTurns, latestAnchor := ps.extractLightweightSubagentContext(sid, tl, turns)
			if !needStreamSentinel && len(mergedTurns) == 0 && len(toolCalls) == 0 && subSummary == nil {
				continue
			}
			if timelines == nil {
				timelines = make(map[string]*SessionTimeline)
			}
			lightTL := &SessionTimeline{
				SessionID:          sid,
				TimelineIncomplete: ps.isSessionTimelineIncompleteLocked(sid),
				Turns:              mergedTurns,
				ToolCalls:          toolCalls,
				ActivitySummary:    subSummary,
			}
			if latestAnchor != nil {
				lightTL.Messages = append(lightTL.Messages, *latestAnchor)
			}
			if needStreamSentinel {
				lightTL.Messages = append(lightTL.Messages, TimelineMessage{Streaming: true})
			}
			timelines[sid] = lightTL
		}
	}

	return StateSnapshot{
		Hosts:     lightHosts,
		Projects:  projects,
		Sessions:  sessions,
		Approvals: approvals,
		Timelines: timelines,
	}
}

func (ps *projectionStore) lightweightSnapshotForLiveActivity(hosts []HostState) StateSnapshot {
	lightHosts := make([]HostState, len(hosts))
	for i, hs := range hosts {
		lightHosts[i] = HostState{
			Host: protocol.HostInfo{
				ID:   hs.Host.ID,
				Name: hs.Host.Name,
			},
		}
	}
	projects := ps.sortedProjectsLocked()
	worktrees := make(map[string][]protocol.WorktreeInfo, len(ps.worktrees))
	for pid, list := range ps.worktrees {
		worktrees[pid] = cloneNonNilSlice(list)
	}
	sessions := make(map[string]protocol.Session, len(ps.sessions))
	for sid, s := range ps.sessions {
		sessions[sid] = cloneSession(s)
	}
	approvals := make(map[string][]protocol.ApprovalRequest, len(ps.approvals))
	for sid, list := range ps.approvals {
		cp := make([]protocol.ApprovalRequest, len(list))
		for i, a := range list {
			cp[i] = cloneApprovalRequest(a)
		}
		approvals[sid] = cp
	}
	plans := make(map[string][]protocol.PlanStep, len(ps.plans))
	for sid, steps := range ps.plans {
		plans[sid] = cloneNonNilSlice(steps)
	}
	var peerPresences map[string]protocol.PeerPresence
	if len(ps.peerPresences) > 0 {
		peerPresences = make(map[string]protocol.PeerPresence, len(ps.peerPresences))
		for sid, pres := range ps.peerPresences {
			if strings.TrimSpace(pres.ActiveTool) != "" || strings.TrimSpace(pres.CurrentIntent) != "" {
				peerPresences[sid] = protocol.PeerPresence{
					SessionID:     pres.SessionID,
					ActiveTool:    pres.ActiveTool,
					CurrentIntent: pres.CurrentIntent,
				}
			}
		}
	}

	var timelines map[string]*SessionTimeline
	for sid, tl := range ps.timelines {
		if tl == nil {
			continue
		}
		sess, hasSess := ps.sessions[sid]
		needStreamSentinel := hasSess &&
			sess.Status != protocol.SessionRunning &&
			ps.isSessionEffectivelyRunningLocked(sid, sess, tl)

		var activeTool *ToolCallState
		for i := len(tl.ToolCalls) - 1; i >= 0; i-- {
			tc := &tl.ToolCalls[i]
			if IsToolCallActive(tc.Status) && (strings.TrimSpace(tc.Name) != "" || strings.TrimSpace(tc.Kind) != "") {
				activeTool = &ToolCallState{
					ToolCallID: tc.ToolCallID,
					Seq:        tc.Seq,
					TurnID:     tc.TurnID,
					Name:       tc.Name,
					Kind:       tc.Kind,
					Status:     tc.Status,
				}
				break
			}
		}
		var activeWL *protocol.WorkLogPayload
		if activeTool == nil {
			for i := len(tl.WorkLog) - 1; i >= 0; i-- {
				wl := &tl.WorkLog[i]
				if IsToolCallActive(wl.Status) && (strings.TrimSpace(wl.Title) != "" || strings.TrimSpace(wl.Kind) != "") {
					var compactSub *protocol.SubagentRunMeta
					if wl.Subagent != nil {
						compactSub = &protocol.SubagentRunMeta{
							ChildSessionID:  wl.Subagent.ChildSessionID,
							Role:            wl.Subagent.Role,
							Harness:         wl.Subagent.Harness,
							Model:           wl.Subagent.Model,
							ReasoningEffort: wl.Subagent.ReasoningEffort,
							Ephemeral:       wl.Subagent.Ephemeral,
						}
					}
					activeWL = &protocol.WorkLogPayload{
						EntryID:  wl.EntryID,
						TurnID:   wl.TurnID,
						Seq:      wl.Seq,
						Title:    wl.Title,
						Kind:     wl.Kind,
						Status:   wl.Status,
						Subagent: compactSub,
					}
					break
				}
			}
		}
		subSummary, mergedTurns, latestAnchor := ps.extractLightweightSubagentContext(sid, tl, nil)
		if !needStreamSentinel && activeTool == nil && activeWL == nil && subSummary == nil {
			continue
		}
		if timelines == nil {
			timelines = make(map[string]*SessionTimeline)
		}
		lightTL := &SessionTimeline{
			SessionID:          sid,
			TimelineIncomplete: ps.isSessionTimelineIncompleteLocked(sid),
			Turns:              mergedTurns,
			ActivitySummary:    subSummary,
		}
		if latestAnchor != nil {
			lightTL.Messages = append(lightTL.Messages, *latestAnchor)
		}
		if needStreamSentinel {
			lightTL.Messages = append(lightTL.Messages, TimelineMessage{Streaming: true})
		}
		if activeTool != nil {
			lightTL.ToolCalls = []ToolCallState{*activeTool}
		}
		if activeWL != nil {
			lightTL.WorkLog = []protocol.WorkLogPayload{*activeWL}
		}
		timelines[sid] = lightTL
	}

	return StateSnapshot{
		Hosts:         lightHosts,
		Projects:      projects,
		Worktrees:     worktrees,
		Sessions:      sessions,
		Approvals:     approvals,
		Plans:         plans,
		PeerPresences: peerPresences,
		Timelines:     timelines,
	}
}

func (ps *projectionStore) lightweightSnapshotForAttention(hosts []HostState) StateSnapshot {
	lightHosts := make([]HostState, len(hosts))
	for i, hs := range hosts {
		lightHosts[i] = HostState{
			Host: protocol.HostInfo{
				ID:   hs.Host.ID,
				Name: hs.Host.Name,
			},
		}
	}
	projects := ps.sortedProjectsLocked()
	worktrees := make(map[string][]protocol.WorktreeInfo, len(ps.worktrees))
	for pid, list := range ps.worktrees {
		worktrees[pid] = cloneNonNilSlice(list)
	}
	sessions := make(map[string]protocol.Session, len(ps.sessions))
	for sid, s := range ps.sessions {
		sessions[sid] = cloneSession(s)
	}
	approvals := make(map[string][]protocol.ApprovalRequest, len(ps.approvals))
	for sid, list := range ps.approvals {
		cp := make([]protocol.ApprovalRequest, len(list))
		for i, a := range list {
			cp[i] = cloneApprovalRequest(a)
		}
		approvals[sid] = cp
	}
	peerOverlaps := make(map[string][]protocol.FileOverlap, len(ps.peerOverlaps))
	for pid, list := range ps.peerOverlaps {
		peerOverlaps[pid] = cloneFileOverlaps(list)
	}
	peerPresences := make(map[string]protocol.PeerPresence, len(ps.peerPresences))
	for sid, pres := range ps.peerPresences {
		peerPresences[sid] = protocol.PeerPresence{
			ProjectID: pres.ProjectID,
			Branch:    pres.Branch,
		}
	}
	diffs := make(map[string]protocol.DiffUpdatedPayload, len(ps.diffs))
	for k, d := range ps.diffs {
		add, del := summarizeDiffTotals(d)
		diffs[k] = protocol.DiffUpdatedPayload{
			WorktreeID:     d.WorktreeID,
			TotalAdditions: add,
			TotalDeletions: del,
		}
	}

	var timelines map[string]*SessionTimeline
	for sid, tl := range ps.timelines {
		if tl == nil {
			continue
		}
		sess, hasSess := ps.sessions[sid]
		needStreamSentinel := hasSess &&
			sess.Status != protocol.SessionRunning &&
			ps.isSessionEffectivelyRunningLocked(sid, sess, tl)
		hasErr := tl.LastError != nil
		var turns map[string]TurnSummary
		var toolCalls []ToolCallState
		if hasSess && !sess.Archived && (sess.Status == protocol.SessionRunning || needStreamSentinel) {
			if !ps.isSessionTimelineIncompleteLocked(sid) || sess.Status == protocol.SessionRunning {
				turns, toolCalls = extractLightweightWorkingHints(tl)
			}
		}
		var subSummary *ActivitySummary
		var latestAnchor *TimelineMessage
		if hasSess && !sess.Archived {
			subSummary, turns, latestAnchor = ps.extractLightweightSubagentContext(sid, tl, turns)
		}
		if !needStreamSentinel && !hasErr && len(turns) == 0 && len(toolCalls) == 0 && subSummary == nil {
			continue
		}
		if timelines == nil {
			timelines = make(map[string]*SessionTimeline)
		}
		lightTL := &SessionTimeline{
			SessionID:          sid,
			TimelineIncomplete: ps.isSessionTimelineIncompleteLocked(sid),
			Turns:              turns,
			ToolCalls:          toolCalls,
			ActivitySummary:    subSummary,
		}
		if latestAnchor != nil {
			lightTL.Messages = append(lightTL.Messages, *latestAnchor)
		}
		if needStreamSentinel {
			lightTL.Messages = append(lightTL.Messages, TimelineMessage{Streaming: true})
		}
		if hasErr {
			lightTL.LastError = cloneSessionError(tl.LastError)
		}
		timelines[sid] = lightTL
	}

	return StateSnapshot{
		Hosts:         lightHosts,
		Projects:      projects,
		Worktrees:     worktrees,
		Sessions:      sessions,
		Approvals:     approvals,
		PeerOverlaps:  peerOverlaps,
		PeerPresences: peerPresences,
		Diffs:         diffs,
		Timelines:     timelines,
	}
}

func cloneRPCError(err *protocol.RPCError) *protocol.RPCError {
	if err == nil {
		return nil
	}
	cp := *err
	if err.Args != nil {
		cp.Args = maps.Clone(err.Args)
	}
	return &cp
}

func cloneHarnesses(in []protocol.HarnessInfo) []protocol.HarnessInfo {
	if len(in) == 0 {
		return nil
	}
	out := make([]protocol.HarnessInfo, len(in))
	for i, h := range in {
		hCopy := h
		if len(h.Models) > 0 {
			hCopy.Models = make([]protocol.ModelInfo, len(h.Models))
			for j, m := range h.Models {
				mCopy := m
				mCopy.Efforts = slices.Clone(m.Efforts)
				hCopy.Models[j] = mCopy
			}
		}
		if h.ModelsFetchedAt != nil {
			ts := *h.ModelsFetchedAt
			hCopy.ModelsFetchedAt = &ts
		}
		out[i] = hCopy
	}
	return out
}

func cloneResolvedModelRoles(in []protocol.ResolvedModelRole) []protocol.ResolvedModelRole {
	if len(in) == 0 {
		return nil
	}
	out := make([]protocol.ResolvedModelRole, len(in))
	for i, r := range in {
		cp := r
		cp.Fallback = slices.Clone(r.Fallback)
		out[i] = cp
	}
	return out
}

func cloneAppUpdateReleases(in []protocol.AppUpdateRelease) []protocol.AppUpdateRelease {
	if len(in) == 0 {
		return nil
	}
	return slices.Clone(in)
}

func cloneHostState(hs HostState) HostState {
	cp := hs
	cp.Host.AddressCandidates = slices.Clone(hs.Host.AddressCandidates)
	cp.LastError = cloneRPCError(hs.LastError)
	cp.Harnesses = cloneHarnesses(hs.Harnesses)
	cp.HarnessUpgrades = cloneHarnessUpgradeStates(hs.HarnessUpgrades)
	cp.Roles = cloneResolvedModelRoles(hs.Roles)
	cp.HostedUpdates = cloneAppUpdateReleases(hs.HostedUpdates)
	cp.UsageQuotas = protocol.CloneUsageQuotasResult(hs.UsageQuotas)
	return cp
}

func cloneSession(s protocol.Session) protocol.Session {
	cp := s
	if s.SourceContext != nil {
		sc := *s.SourceContext
		cp.SourceContext = &sc
	}
	if s.LastCompletedAt != nil {
		t := *s.LastCompletedAt
		cp.LastCompletedAt = &t
	}
	cp.UsedHarnesses = slices.Clone(s.UsedHarnesses)
	cp.BackgroundActivities = slices.Clone(s.BackgroundActivities)
	return cp
}

func mergeSessionUpdate(existing, incoming protocol.Session) protocol.Session {
	merged := cloneSession(existing)
	if strings.TrimSpace(incoming.ProjectID) != "" {
		merged.ProjectID = incoming.ProjectID
	}
	if strings.TrimSpace(incoming.WorktreeID) != "" {
		merged.WorktreeID = incoming.WorktreeID
	}
	if strings.TrimSpace(incoming.HostID) != "" {
		merged.HostID = incoming.HostID
	}
	if strings.TrimSpace(incoming.ParentSessionID) != "" {
		merged.ParentSessionID = incoming.ParentSessionID
	}
	if strings.TrimSpace(incoming.Role) != "" {
		merged.Role = incoming.Role
	}
	if incoming.Ephemeral {
		merged.Ephemeral = true
	}
	if strings.TrimSpace(incoming.Title) != "" {
		merged.Title = incoming.Title
	}
	harnessSwitched := false
	if incoming.Harness != "" {
		if existing.Harness != "" && incoming.Harness != existing.Harness {
			harnessSwitched = true
		}
		merged.Harness = incoming.Harness
	}
	if incoming.LastTurnHarness != "" {
		merged.LastTurnHarness = incoming.LastTurnHarness
	}
	merged.UsedHarnesses = MergeUsedHarnesses(merged.UsedHarnesses, incoming.UsedHarnesses...)
	if incoming.LastTurnHarness != "" {
		merged.UsedHarnesses = MergeUsedHarnesses(merged.UsedHarnesses, incoming.LastTurnHarness)
	}
	if strings.TrimSpace(incoming.Model) != "" {
		merged.Model = incoming.Model
	} else if harnessSwitched && strings.TrimSpace(incoming.ProjectID) != "" {
		merged.Model = ""
	}
	if strings.TrimSpace(incoming.ReasoningEffort) != "" {
		merged.ReasoningEffort = incoming.ReasoningEffort
	}
	if incoming.AccessMode != "" {
		merged.AccessMode = incoming.AccessMode
	}
	if incoming.Status != "" {
		merged.Status = incoming.Status
	}
	if incoming.Status == protocol.SessionStopped || incoming.Status == protocol.SessionError {
		merged.BackgroundSubagents = 0
		merged.BackgroundTools = 0
		merged.BackgroundActivities = nil
	} else if len(incoming.BackgroundActivities) > 0 || incoming.BackgroundSubagents > 0 || incoming.BackgroundTools > 0 {
		normItems := protocol.NormalizeBackgroundActivities(incoming.BackgroundActivities)
		subagents := max(0, incoming.BackgroundSubagents)
		tools := max(0, incoming.BackgroundTools)
		if len(normItems) > 0 {
			iSub, iTool := protocol.SummarizeBackgroundActivities(normItems)
			subagents = max(subagents, iSub)
			tools = max(tools, iTool)
		}
		merged.BackgroundSubagents = subagents
		merged.BackgroundTools = tools
		merged.BackgroundActivities = normItems
	}
	if incoming.Capabilities != (protocol.Capabilities{}) {
		merged.Capabilities = incoming.Capabilities
	}
	if incoming.SourceContext != nil {
		sc := *incoming.SourceContext
		merged.SourceContext = &sc
	}
	if incoming.LastSeq > merged.LastSeq {
		merged.LastSeq = incoming.LastSeq
	}
	if strings.TrimSpace(incoming.ProjectID) != "" {
		merged.Archived = incoming.Archived
		merged.UnreadApprovals = incoming.UnreadApprovals
		merged.Unread = incoming.Unread
		merged.Muted = incoming.Muted
		merged.Pinned = incoming.Pinned
		merged.Additions = incoming.Additions
		merged.Deletions = incoming.Deletions
	} else {
		if incoming.Archived {
			merged.Archived = true
		}
		if incoming.UnreadApprovals != 0 {
			merged.UnreadApprovals = incoming.UnreadApprovals
		}
		if incoming.Unread {
			merged.Unread = true
		}
		if incoming.Muted {
			merged.Muted = true
		}
		if incoming.Pinned {
			merged.Pinned = true
		}
		if incoming.Additions != 0 {
			merged.Additions = incoming.Additions
		}
		if incoming.Deletions != 0 {
			merged.Deletions = incoming.Deletions
		}
	}
	if !incoming.CreatedAt.IsZero() {
		merged.CreatedAt = incoming.CreatedAt
	}
	if !incoming.UpdatedAt.IsZero() {
		merged.UpdatedAt = incoming.UpdatedAt
	}
	if incoming.LastCompletedAt != nil && !incoming.LastCompletedAt.IsZero() {
		if merged.LastCompletedAt == nil || !incoming.LastCompletedAt.Before(*merged.LastCompletedAt) {
			t := *incoming.LastCompletedAt
			merged.LastCompletedAt = &t
		}
	}
	return merged
}

func normalizeNonNormalStopReason(raw string) string {
	sr := strings.ToLower(strings.TrimSpace(raw))
	switch sr {
	case "", "end_turn", "stop", "completed", "normal":
		return ""
	case "canceled":
		return "cancelled"
	default:
		return sr
	}
}

func workLogProgressKey(turnID, entryID string) string {
	return strings.TrimSpace(turnID) + "\x00" + strings.TrimSpace(entryID)
}

func (ps *projectionStore) recordWorkLogProgressSummary(
	sid, wlKey string,
	existing, incoming protocol.WorkLogPayload,
	ts time.Time,
	isOlder bool,
) {
	if sid == "" || wlKey == "" {
		return
	}
	existingSum := strings.TrimSpace(existing.Summary)
	incomingSum := strings.TrimSpace(incoming.Summary)
	if existingSum == "" && incomingSum == "" {
		return
	}
	appendUnique := func(text string, at time.Time, prepend bool) {
		text = strings.TrimSpace(text)
		if text == "" {
			return
		}
		if ps.workLogProgress[sid] == nil {
			ps.workLogProgress[sid] = make(map[string][]CollabUpdate)
		}
		list := ps.workLogProgress[sid][wlKey]
		for _, u := range list {
			if u.Text == text {
				return
			}
		}
		upd := CollabUpdate{Text: text, At: at}
		if prepend {
			list = append([]CollabUpdate{upd}, list...)
		} else {
			list = append(list, upd)
		}
		if len(list) > maxCollabUpdates*2 {
			list = list[len(list)-maxCollabUpdates*2:]
		}
		ps.workLogProgress[sid][wlKey] = list
	}

	if isOlder {
		if incomingSum != "" && incomingSum != existingSum &&
			(IsActivityStatusActive(incoming.Status) || reProgressLine.MatchString(incomingSum)) {
			appendUnique(incomingSum, ts, true)
		}
		return
	}

	if existingSum != "" && existingSum != incomingSum &&
		(IsActivityStatusActive(existing.Status) || reProgressLine.MatchString(existingSum)) {
		appendUnique(existingSum, time.Time{}, false)
	}
	if incomingSum != "" && incomingSum != existingSum &&
		(IsActivityStatusActive(incoming.Status) || reProgressLine.MatchString(incomingSum)) {
		appendUnique(incomingSum, ts, false)
	}
}

func applyWorkLogProgressUpdates(items []ActivityItem, progressByKey map[string][]CollabUpdate) {
	if len(items) == 0 || len(progressByKey) == 0 {
		return
	}
	for i := range items {
		c := items[i].Collab
		if c == nil || c.Kind != CollabKindAssignment {
			continue
		}
		hist := progressByKey[workLogProgressKey(items[i].TurnID, items[i].ID)]
		if len(hist) == 0 {
			hist = progressByKey[workLogProgressKey("", items[i].ID)]
		}
		if len(hist) == 0 {
			continue
		}
		seen := make(map[string]bool, len(hist)+len(c.Updates))
		merged := make([]CollabUpdate, 0, len(hist)+len(c.Updates))
		add := func(u CollabUpdate) {
			txt := strings.TrimSpace(u.Text)
			if txt == "" || txt == c.Brief || txt == c.Handoff || seen[txt] {
				return
			}
			seen[txt] = true
			u.Text = txt
			merged = append(merged, u)
		}
		for _, u := range hist {
			add(u)
		}
		for _, u := range c.Updates {
			add(u)
		}
		if len(merged) > maxCollabUpdates {
			merged = merged[len(merged)-maxCollabUpdates:]
		}
		c.Updates = merged
	}
}

func stripSteerCombinedPrefix(messages []TimelineMessage, targetIdx int, turnID, baseMsgID, finalContent, curText string) string {
	if finalContent == "" || targetIdx <= 0 {
		return finalContent
	}
	var priorSegs []string
	var rawConcat strings.Builder
	for j := 0; j < targetIdx && j < len(messages); j++ {
		m := &messages[j]
		if m.Role != protocol.RoleAssistant {
			continue
		}
		if turnID != "" && m.TurnID != "" && m.TurnID != turnID {
			continue
		}
		if !matchesScopedTimelineID(m.ID, turnID, baseMsgID) {
			continue
		}
		if m.Content != "" {
			priorSegs = append(priorSegs, m.Content)
			rawConcat.WriteString(m.Content)
		}
	}
	if len(priorSegs) == 0 {
		return finalContent
	}

	// Fast path: exact concatenation prefix match.
	if combined := rawConcat.String(); combined != "" && strings.HasPrefix(finalContent, combined) {
		rem := strings.TrimPrefix(finalContent, combined)
		if curText != "" && strings.TrimSpace(rem) == strings.TrimSpace(curText) {
			return curText
		}
		if curText == "" && strings.TrimSpace(rem) != "" {
			return strings.TrimLeft(rem, " \t\r\n")
		}
	}

	// Whitespace-tolerant sequential match across 1 or more pre-steer segments.
	cursor := finalContent
	matchedAny := false
	for _, seg := range priorSegs {
		segTrim := strings.TrimSpace(seg)
		if segTrim == "" {
			continue
		}
		cursor = strings.TrimLeft(cursor, " \t\r\n")
		if !strings.HasPrefix(cursor, segTrim) {
			return finalContent
		}
		cursor = cursor[len(segTrim):]
		matchedAny = true
	}
	if !matchedAny {
		return finalContent
	}
	remTrim := strings.TrimSpace(cursor)
	if curText != "" {
		curTrim := strings.TrimSpace(curText)
		if remTrim == curTrim {
			return curText
		}
		if curTrim != "" && strings.HasPrefix(remTrim, curTrim) {
			return strings.TrimLeft(cursor, " \t\r\n")
		}
	} else if remTrim != "" {
		return strings.TrimLeft(cursor, " \t\r\n")
	}
	return finalContent
}

func findToolCallIndexReverse(toolCalls []ToolCallState, toolCallID, turnID string) int {
	if toolCallID == "" {
		return -1
	}
	wantTurn := strings.TrimSpace(turnID)
	for i := len(toolCalls) - 1; i >= 0; i-- {
		if toolCalls[i].ToolCallID != toolCallID {
			continue
		}
		candTurn := strings.TrimSpace(toolCalls[i].TurnID)
		if wantTurn != "" && candTurn != "" && candTurn != wantTurn {
			continue
		}
		return i
	}
	return -1
}

func findWorkLogIndexReverse(workLog []protocol.WorkLogPayload, entryID, turnID string) int {
	if entryID == "" {
		return -1
	}
	wantTurn := strings.TrimSpace(turnID)
	for i := len(workLog) - 1; i >= 0; i-- {
		if workLog[i].EntryID != entryID {
			continue
		}
		candTurn := strings.TrimSpace(workLog[i].TurnID)
		if wantTurn != "" && candTurn != "" && candTurn != wantTurn {
			continue
		}
		return i
	}
	return -1
}

const timelineSegmentSep = "::seg"

func stripTimelineSegmentSuffix(id string) string {
	idx := strings.LastIndex(id, timelineSegmentSep)
	if idx < 0 {
		return id
	}
	rest := id[idx+len(timelineSegmentSep):]
	if len(rest) == 0 {
		return id
	}
	for i := 0; i < len(rest); i++ {
		if rest[i] < '0' || rest[i] > '9' {
			return id
		}
	}
	return id[:idx]
}

func matchesScopedTimelineID(existingID, turnID, rawID string) bool {
	if existingID == rawID {
		return true
	}
	base := stripTimelineSegmentSuffix(existingID)
	if base == rawID {
		return true
	}
	if turnID != "" && base == turnID+":"+rawID {
		return true
	}
	return false
}

func advanceMessageProgress(msg *TimelineMessage, seq uint64, ts time.Time) {
	if msg == nil {
		return
	}
	if seq > 0 && seq > msg.LastSeq && seq > msg.Seq {
		msg.LastSeq = seq
	}
	if !ts.IsZero() && ts.After(msg.UpdatedAt) && ts.After(msg.Timestamp) {
		msg.UpdatedAt = ts
	}
}

func hasUserBarrierBetween(messages []TimelineMessage, candidateIdx int, evSeq uint64) bool {
	if candidateIdx < 0 || candidateIdx >= len(messages) {
		return false
	}
	candSeq := messages[candidateIdx].Seq
	if candSeq > 0 && evSeq > 0 {
		lo, hi := candSeq, evSeq
		if evSeq < candSeq {
			lo, hi = evSeq, candSeq
		}
		for j := range messages {
			if j == candidateIdx || messages[j].Role != protocol.RoleUser {
				continue
			}
			if s := messages[j].Seq; s > lo && s < hi {
				return true
			}
		}
		return false
	}
	for j := candidateIdx + 1; j < len(messages); j++ {
		if messages[j].Role == protocol.RoleUser {
			return true
		}
	}
	return false
}

func hasUserBarrierBetweenSeqs(messages []TimelineMessage, candSeq, evSeq uint64) bool {
	if candSeq == 0 || evSeq == 0 || len(messages) == 0 {
		return false
	}
	lo, hi := candSeq, evSeq
	if evSeq < candSeq {
		lo, hi = evSeq, candSeq
	}
	for j := range messages {
		if messages[j].Role != protocol.RoleUser {
			continue
		}
		if s := messages[j].Seq; s > lo && s < hi {
			return true
		}
	}
	return false
}

func allocateUniqueTimelineMessageID(messages []TimelineMessage, baseID string) string {
	exists := func(cand string) bool {
		for i := range messages {
			if messages[i].ID == cand {
				return true
			}
		}
		return false
	}
	if !exists(baseID) {
		return baseID
	}
	for seg := 1; ; seg++ {
		cand := fmt.Sprintf("%s%s%d", baseID, timelineSegmentSep, seg)
		if !exists(cand) {
			return cand
		}
	}
}

func allocateUniqueThoughtID(thoughts []ThoughtBlock, baseID string) string {
	exists := func(cand string) bool {
		for i := range thoughts {
			if thoughts[i].ThoughtID == cand {
				return true
			}
		}
		return false
	}
	if !exists(baseID) {
		return baseID
	}
	for seg := 1; ; seg++ {
		cand := fmt.Sprintf("%s%s%d", baseID, timelineSegmentSep, seg)
		if !exists(cand) {
			return cand
		}
	}
}

func findOrScopeTimelineMessageForEvent(messages []TimelineMessage, turnID, msgID string, evSeq uint64) (idx int, resolvedID string, preBarrierIdx int) {
	preBarrierIdx = -1
	if turnID == "" {
		matchedIdx := -1
		matchedID := ""
		for i := len(messages) - 1; i >= 0; i-- {
			if matchesScopedTimelineID(messages[i].ID, "", msgID) {
				if hasUserBarrierBetween(messages, i, evSeq) {
					if preBarrierIdx < 0 {
						preBarrierIdx = i
					}
					continue
				}
				if matchedIdx < 0 {
					matchedIdx = i
					matchedID = messages[i].ID
				}
			}
		}
		if matchedIdx >= 0 {
			return matchedIdx, matchedID, preBarrierIdx
		}
		if preBarrierIdx >= 0 {
			return -1, allocateUniqueTimelineMessageID(messages, msgID), preBarrierIdx
		}
		return -1, msgID, -1
	}

	scopedID := turnID + ":" + msgID
	hasOtherTurnSameID := false
	matchedIdx := -1
	matchedID := ""
	for i := len(messages) - 1; i >= 0; i-- {
		m := &messages[i]
		sameTurnMatch := m.TurnID == turnID && matchesScopedTimelineID(m.ID, turnID, msgID)
		unkeyedMatch := m.TurnID == "" && matchesScopedTimelineID(m.ID, "", msgID)
		if sameTurnMatch || unkeyedMatch {
			if hasUserBarrierBetween(messages, i, evSeq) {
				if preBarrierIdx < 0 {
					preBarrierIdx = i
				}
				continue
			}
			if matchedIdx < 0 {
				matchedIdx = i
				matchedID = m.ID
			}
			continue
		}
		if m.TurnID != "" && m.TurnID != turnID && matchesScopedTimelineID(m.ID, "", msgID) {
			hasOtherTurnSameID = true
		}
	}
	if matchedIdx >= 0 {
		return matchedIdx, matchedID, preBarrierIdx
	}
	baseID := msgID
	if hasOtherTurnSameID {
		baseID = scopedID
	}
	if preBarrierIdx >= 0 {
		return -1, allocateUniqueTimelineMessageID(messages, baseID), preBarrierIdx
	}
	return -1, baseID, -1
}

func findOrScopeThoughtBlockForEvent(
	thoughts []ThoughtBlock,
	messages []TimelineMessage,
	turnID, thoughtID string,
	evSeq uint64,
	hasDelta bool,
) (int, string) {
	if turnID == "" {
		openPreBarrierIdx := -1
		hadCollision := false
		for i := len(thoughts) - 1; i >= 0; i-- {
			if !matchesScopedTimelineID(thoughts[i].ThoughtID, "", thoughtID) {
				continue
			}
			if hasUserBarrierBetweenSeqs(messages, thoughts[i].Seq, evSeq) {
				hadCollision = true
				if !hasDelta && !thoughts[i].Completed && openPreBarrierIdx < 0 {
					openPreBarrierIdx = i
				}
				continue
			}
			if hasDelta && thoughts[i].Completed {
				tbMaxSeq := max(thoughts[i].Seq, thoughts[i].LastSeq)
				if evSeq > 0 && tbMaxSeq > 0 && evSeq < tbMaxSeq {
					return i, thoughts[i].ThoughtID
				}
				hadCollision = true
				continue
			}
			return i, thoughts[i].ThoughtID
		}
		if openPreBarrierIdx >= 0 {
			return openPreBarrierIdx, thoughts[openPreBarrierIdx].ThoughtID
		}
		if hadCollision {
			return -1, allocateUniqueThoughtID(thoughts, thoughtID)
		}
		return -1, thoughtID
	}

	scopedID := turnID + ":" + thoughtID
	hasOtherTurnSameID := false
	openPreBarrierIdx := -1
	hadCollision := false
	for i := len(thoughts) - 1; i >= 0; i-- {
		t := &thoughts[i]
		sameTurnMatch := t.TurnID == turnID && matchesScopedTimelineID(t.ThoughtID, turnID, thoughtID)
		unkeyedMatch := t.TurnID == "" && matchesScopedTimelineID(t.ThoughtID, "", thoughtID)
		if sameTurnMatch || unkeyedMatch {
			if hasUserBarrierBetweenSeqs(messages, t.Seq, evSeq) {
				hadCollision = true
				if !hasDelta && !t.Completed && openPreBarrierIdx < 0 {
					openPreBarrierIdx = i
				}
				continue
			}
			if hasDelta && t.Completed {
				tbMaxSeq := max(t.Seq, t.LastSeq)
				if evSeq > 0 && tbMaxSeq > 0 && evSeq < tbMaxSeq {
					return i, t.ThoughtID
				}
				hadCollision = true
				continue
			}
			return i, t.ThoughtID
		}
		if t.TurnID != "" && t.TurnID != turnID && matchesScopedTimelineID(t.ThoughtID, "", thoughtID) {
			hasOtherTurnSameID = true
		}
	}
	if openPreBarrierIdx >= 0 {
		return openPreBarrierIdx, thoughts[openPreBarrierIdx].ThoughtID
	}
	baseID := thoughtID
	if hasOtherTurnSameID {
		baseID = scopedID
	}
	if hadCollision {
		return -1, allocateUniqueThoughtID(thoughts, baseID)
	}
	return -1, baseID
}

func turnHarnessForTimeline(tl *SessionTimeline, turnID string) protocol.HarnessKind {
	if tl == nil || turnID == "" {
		return ""
	}
	for i := len(tl.Messages) - 1; i >= 0; i-- {
		if tl.Messages[i].TurnID == turnID && tl.Messages[i].Harness != "" {
			return tl.Messages[i].Harness
		}
	}
	return ""
}

func cloneNonNilSlice[S ~[]E, E any](s S) S {
	if len(s) == 0 {
		return S{}
	}
	return slices.Clone(s)
}

func (ps *projectionStore) cloneTimeline(sid string, tl *SessionTimeline) *SessionTimeline {
	if tl == nil {
		return nil
	}
	cp := cloneTimelineWithSummary(tl, ps.cachedActivitySummary(sid, tl), true)
	ps.applyProjectedTimelineStateLocked(sid, cp)
	return cp
}

func cloneTimelineWithoutActivity(tl *SessionTimeline) *SessionTimeline {
	return cloneTimelineWithSummary(tl, nil, true)
}

func cloneTimeline(tl *SessionTimeline) *SessionTimeline {
	return cloneTimelineWithSummary(tl, nil, false)
}

func cloneTimelineWithSummary(tl *SessionTimeline, precomputedSummary *ActivitySummary, usePrecomputed bool) *SessionTimeline {
	if tl == nil {
		return nil
	}
	cp := &SessionTimeline{
		SessionID:          tl.SessionID,
		TimelineIncomplete: tl.TimelineIncomplete,
		Messages:           make([]TimelineMessage, len(tl.Messages)),
		Thoughts:           cloneNonNilSlice(tl.Thoughts),
		WorkLog:            make([]protocol.WorkLogPayload, len(tl.WorkLog)),
		ToolCalls:          make([]ToolCallState, len(tl.ToolCalls)),
		Optimistic:         make([]OptimisticMessage, len(tl.Optimistic)),
	}
	for i := range cp.Thoughts {
		if !cp.Thoughts[i].Completed && cp.Thoughts[i].Content != "" {
			cp.Thoughts[i].Content = strings.Clone(cp.Thoughts[i].Content)
		}
	}
	for i, opt := range tl.Optimistic {
		optCopy := opt
		optCopy.Attachments = slices.Clone(opt.Attachments)
		optCopy.Annotations = slices.Clone(opt.Annotations)
		cp.Optimistic[i] = optCopy
	}
	if len(tl.PeerMessages) > 0 {
		cp.PeerMessages = make([]protocol.PeerMessage, len(tl.PeerMessages))
		for i, pm := range tl.PeerMessages {
			cp.PeerMessages[i] = clonePeerMessage(pm)
		}
	}
	if len(tl.QueuedTurns) > 0 {
		cp.QueuedTurns = make([]QueuedTurn, len(tl.QueuedTurns))
		for i, q := range tl.QueuedTurns {
			qCopy := q
			qCopy.Attachments = slices.Clone(q.Attachments)
			cp.QueuedTurns[i] = qCopy
		}
	}
	for i, m := range tl.Messages {
		mCopy := m
		if mCopy.Streaming && mCopy.Content != "" {
			mCopy.Content = strings.Clone(mCopy.Content)
		}
		mCopy.Attachments = slices.Clone(m.Attachments)
		mCopy.Annotations = slices.Clone(m.Annotations)
		cp.Messages[i] = mCopy
	}
	for i, w := range tl.WorkLog {
		wCopy := w
		wCopy.FilePaths = slices.Clone(w.FilePaths)
		wCopy.Subagent = cloneSubagentRunMeta(w.Subagent)
		cp.WorkLog[i] = wCopy
	}
	for i, tc := range tl.ToolCalls {
		tcCopy := tc
		tcCopy.Input = bytes.Clone(tc.Input)
		tcCopy.Locations = slices.Clone(tc.Locations)
		cp.ToolCalls[i] = tcCopy
	}
	if usePrecomputed {
		cp.ActivitySummary = precomputedSummary
	} else if len(cp.ToolCalls) > 0 || len(cp.WorkLog) > 0 {
		sum := SummarizeActivity(cp.ToolCalls, cp.WorkLog)
		cp.ActivitySummary = &sum
	} else if tl.ActivitySummary != nil {
		cp.ActivitySummary = cloneActivitySummary(tl.ActivitySummary)
	}
	if len(tl.Turns) > 0 {
		cp.Turns = make(map[string]TurnSummary, len(tl.Turns))
		for k, v := range tl.Turns {
			vCopy := v
			if v.Usage != nil {
				u := *v.Usage
				vCopy.Usage = &u
			}
			cp.Turns[k] = vCopy
		}
	}
	if tl.LastError != nil {
		errCopy := *tl.LastError
		if errCopy.Error.Args != nil {
			errCopy.Error.Args = maps.Clone(errCopy.Error.Args)
		}
		cp.LastError = &errCopy
	}
	return cp
}

func cloneDiffFileStats(in []protocol.DiffFileStat) []protocol.DiffFileStat {
	if in == nil {
		return nil
	}
	out := make([]protocol.DiffFileStat, len(in))
	for i, f := range in {
		cp := f
		if f.ModifiedAt != nil {
			ts := *f.ModifiedAt
			cp.ModifiedAt = &ts
		}
		out[i] = cp
	}
	return out
}

func cloneDiffPayload(d protocol.DiffUpdatedPayload) protocol.DiffUpdatedPayload {
	cp := d
	cp.Files = cloneDiffFileStats(d.Files)
	return cp
}

func cloneApprovalRequest(a protocol.ApprovalRequest) protocol.ApprovalRequest {
	cp := a
	cp.FilePaths = slices.Clone(a.FilePaths)
	cp.Options = cloneNonNilSlice(a.Options)
	if len(a.Questions) > 0 {
		cp.Questions = make([]protocol.QuestionPrompt, len(a.Questions))
		for i, q := range a.Questions {
			qcp := q
			qcp.Options = slices.Clone(q.Options)
			cp.Questions[i] = qcp
		}
	}
	return cp
}

func cloneSlashCommands(in []protocol.SlashCommand) []protocol.SlashCommand {
	if len(in) == 0 {
		return []protocol.SlashCommand{}
	}
	out := make([]protocol.SlashCommand, len(in))
	copy(out, in)
	return out
}

func clonePeerMessage(m protocol.PeerMessage) protocol.PeerMessage {
	cp := m
	cp.Artifacts = slices.Clone(m.Artifacts)
	if m.ReadAt != nil {
		ts := *m.ReadAt
		cp.ReadAt = &ts
	}
	return cp
}

func clonePeerPresence(p protocol.PeerPresence) protocol.PeerPresence {
	cp := p
	cp.TouchedFiles = slices.Clone(p.TouchedFiles)
	cp.ClaimedPaths = slices.Clone(p.ClaimedPaths)
	return cp
}

func cloneFileOverlap(o protocol.FileOverlap) protocol.FileOverlap {
	cp := o
	cp.SessionIDs = slices.Clone(o.SessionIDs)
	cp.SessionTitles = slices.Clone(o.SessionTitles)
	cp.Branches = slices.Clone(o.Branches)
	return cp
}

func cloneFileOverlaps(in []protocol.FileOverlap) []protocol.FileOverlap {
	if len(in) == 0 {
		return []protocol.FileOverlap{}
	}
	out := make([]protocol.FileOverlap, len(in))
	for i, o := range in {
		out[i] = cloneFileOverlap(o)
	}
	return out
}

func decodeSingleOrWrapped[T any](raw json.RawMessage, field string, out *T) error {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &obj); err == nil {
		if inner, ok := obj[field]; ok && len(bytes.TrimSpace(inner)) > 0 {
			return json.Unmarshal(inner, out)
		}
	}
	return json.Unmarshal(trimmed, out)
}

func decodeSliceOrWrapped[T any](raw json.RawMessage, field string) ([]T, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, nil
	}
	if trimmed[0] == '[' {
		var list []T
		if err := json.Unmarshal(trimmed, &list); err != nil {
			return nil, err
		}
		return list, nil
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &obj); err != nil {
		return nil, err
	}
	if inner, ok := obj[field]; ok {
		var list []T
		if err := json.Unmarshal(inner, &list); err != nil {
			return nil, err
		}
		return list, nil
	}
	return nil, nil
}
