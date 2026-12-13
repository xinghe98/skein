package client

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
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
	Host          protocol.HostInfo      `json:"host"`
	ActiveMode    protocol.TransportMode `json:"active_mode"`
	Phase         ConnectionPhase        `json:"phase"`
	SyncLocalSeq  uint64                 `json:"sync_local_seq"`
	SyncTargetSeq uint64                 `json:"sync_target_seq"`
	LastError     *protocol.RPCError     `json:"last_error,omitempty"`
	Harnesses     []protocol.HarnessInfo `json:"harnesses,omitempty"`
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
	TurnID      string                       `json:"turn_id,omitempty"`
	Role        protocol.MessageRole         `json:"role"`
	Harness     protocol.HarnessKind         `json:"harness,omitempty"`
	Content     string                       `json:"content"`
	Attachments []protocol.ContextAttachment `json:"attachments,omitempty"`
	Annotations []protocol.InlineAnnotation  `json:"annotations,omitempty"`
	Steered     bool                         `json:"steered,omitempty"`
	Streaming   bool                         `json:"streaming,omitempty"`
	ClientMsgID string                       `json:"client_msg_id,omitempty"`
	Timestamp   time.Time                    `json:"timestamp"`
}

// ThoughtBlock represents a collapsible reasoning block accumulated from EventThoughtDelta.
type ThoughtBlock struct {
	ThoughtID  string    `json:"thought_id"`
	Seq        uint64    `json:"seq"`
	TurnID     string    `json:"turn_id,omitempty"`
	Content    string    `json:"content"`
	DurationMs int64     `json:"duration_ms,omitempty"`
	Completed  bool      `json:"completed"`
	Timestamp  time.Time `json:"timestamp"`
}

// ToolCallState tracks a tool execution across EventToolCallStarted and EventToolCallUpdated.
type ToolCallState struct {
	ToolCallID string                  `json:"tool_call_id"`
	Seq        uint64                  `json:"seq"`
	TurnID     string                  `json:"turn_id,omitempty"`
	Name       string                  `json:"name"`
	Kind       string                  `json:"kind"`
	Input      json.RawMessage         `json:"input,omitempty"`
	Output     string                  `json:"output,omitempty"`
	Locations  []protocol.FileLocation `json:"locations,omitempty"`
	Additions  int                     `json:"additions,omitempty"`
	Deletions  int                     `json:"deletions,omitempty"`
	Status     string                  `json:"status"`
	Timestamp  time.Time               `json:"timestamp"`
	UpdatedAt  time.Time               `json:"updated_at,omitempty"`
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
	FirstTokenAt          time.Time            `json:"first_token_at,omitempty"`
	LastTokenAt           time.Time            `json:"last_token_at,omitempty"`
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
	SessionID       string                        `json:"session_id"`
	Messages        []TimelineMessage             `json:"messages"`
	Thoughts        []ThoughtBlock                `json:"thoughts"`
	WorkLog         []protocol.WorkLogPayload     `json:"work_log"`
	ToolCalls       []ToolCallState               `json:"tool_calls"`
	ActivitySummary *ActivitySummary              `json:"activity_summary,omitempty"`
	PeerMessages    []protocol.PeerMessage        `json:"peer_messages,omitempty"`
	QueuedTurns     []QueuedTurn                  `json:"queued_turns,omitempty"`
	Optimistic      []OptimisticMessage           `json:"optimistic"`
	Turns           map[string]TurnSummary        `json:"turns,omitempty"`
	LastError       *protocol.SessionErrorPayload `json:"last_error,omitempty"`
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

type projectionStore struct {
	projects           map[string]protocol.Project
	projectHosts       map[string]string
	worktrees          map[string][]protocol.WorktreeInfo
	branches        map[string][]protocol.BranchRef
	worktreeFiles   map[string][]string
	sessions        map[string]protocol.Session
	sessionCommands map[string][]protocol.SlashCommand
	timelines       map[string]*SessionTimeline
	diffs           map[string]protocol.DiffUpdatedPayload
	plans           map[string][]protocol.PlanStep
	approvals       map[string][]protocol.ApprovalRequest
	approvalHosts   map[string]string
	optimistic      map[string]*optimisticRecord
	peerOverlaps            map[string][]protocol.FileOverlap
	peerPresences           map[string]protocol.PeerPresence
	peerPolicies            map[string]protocol.PeerPolicy
	peerPolicyExplicit      map[string]bool
	sessionLastProjectedSeq     map[string]uint64
	sessionLatestStatus         map[string]protocol.SessionStatus
	sessionStatusSeq            map[string]uint64
	sessionSyntheticPlaceholder map[string]bool
	sessionAppliedSeqs          map[string]map[uint64]uint64
	sessionAppliedFloor         map[string]uint64
	sessionFirstSeq             map[string]seqFingerprint
	sessionBackfilled           map[string]bool
	sessionSawCreate            map[string]bool
	turnStreamTrack             map[string]*turnStreamTracker
}

type seqFingerprint struct {
	seq uint64
	fp  uint64
}

const (
	maxSessionAppliedSeqWindow = 512
	maxProjectedToolOutputRunes = 4096
	maxProjectedToolInputBytes  = 4096
)

type turnStreamTracker struct {
	samples    []turnStreamSample
	lastToolAt time.Time
}

func newProjectionStore() *projectionStore {
	return &projectionStore{
		projects:                    make(map[string]protocol.Project),
		projectHosts:                make(map[string]string),
		worktrees:                   make(map[string][]protocol.WorktreeInfo),
		branches:                    make(map[string][]protocol.BranchRef),
		worktreeFiles:               make(map[string][]string),
		sessions:                    make(map[string]protocol.Session),
		sessionCommands:             make(map[string][]protocol.SlashCommand),
		timelines:                   make(map[string]*SessionTimeline),
		diffs:                       make(map[string]protocol.DiffUpdatedPayload),
		plans:                       make(map[string][]protocol.PlanStep),
		approvals:                   make(map[string][]protocol.ApprovalRequest),
		approvalHosts:               make(map[string]string),
		optimistic:                  make(map[string]*optimisticRecord),
		peerOverlaps:                make(map[string][]protocol.FileOverlap),
		peerPresences:               make(map[string]protocol.PeerPresence),
		peerPolicies:                make(map[string]protocol.PeerPolicy),
		peerPolicyExplicit:          make(map[string]bool),
		sessionLastProjectedSeq:     make(map[string]uint64),
		sessionLatestStatus:         make(map[string]protocol.SessionStatus),
		sessionStatusSeq:            make(map[string]uint64),
		sessionSyntheticPlaceholder: make(map[string]bool),
		sessionAppliedSeqs:          make(map[string]map[uint64]uint64),
		sessionAppliedFloor:         make(map[string]uint64),
		sessionFirstSeq:             make(map[string]seqFingerprint),
		sessionBackfilled:           make(map[string]bool),
		sessionSawCreate:            make(map[string]bool),
		turnStreamTrack:             make(map[string]*turnStreamTracker),
	}
}

func (ps *projectionStore) SetWorktreeFiles(key string, files []string) {
	key = strings.TrimSpace(key)
	if key == "" {
		return
	}
	if files == nil {
		ps.worktreeFiles[key] = []string{}
		return
	}
	ps.worktreeFiles[key] = slices.Clone(files)
}

func (ps *projectionStore) SetSessionCommands(sessionID string, cmds []protocol.SlashCommand) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return
	}
	ps.sessionCommands[sessionID] = cloneSlashCommands(cmds)
}

func (ps *projectionStore) ensureTimeline(sessionID string) *SessionTimeline {
	tl, ok := ps.timelines[sessionID]
	if !ok {
		tl = &SessionTimeline{
			SessionID: sessionID,
			Turns:     make(map[string]TurnSummary),
		}
		ps.timelines[sessionID] = tl
	}
	return tl
}

func (ps *projectionStore) putOptimistic(rec *optimisticRecord) {
	ps.optimistic[rec.msg.ClientMsgID] = rec
	tl := ps.ensureTimeline(rec.msg.SessionID)
	for i := range tl.Optimistic {
		if tl.Optimistic[i].ClientMsgID == rec.msg.ClientMsgID {
			tl.Optimistic[i] = rec.msg
			return
		}
	}
	tl.Optimistic = append(tl.Optimistic, rec.msg)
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
			return true
		}
	}
	// Also sweep other timelines if sessionID differed.
	for _, tl := range ps.timelines {
		idx := slices.IndexFunc(tl.Optimistic, func(m OptimisticMessage) bool {
			return m.ClientMsgID == clientMsgID
		})
		if idx >= 0 {
			tl.Optimistic = slices.Delete(tl.Optimistic, idx, idx+1)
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
	fp := eventEnvelopeFingerprint(ev)
	if first, ok := ps.sessionFirstSeq[sid]; ok && ev.Seq == first.seq {
		return first.fp == fp
	}
	if applied := ps.sessionAppliedSeqs[sid]; applied != nil {
		if prevFP, exists := applied[ev.Seq]; exists {
			return prevFP == fp
		}
	}
	if floor := ps.sessionAppliedFloor[sid]; floor > 0 && ev.Seq <= floor {
		return true
	}
	return false
}

func (ps *projectionStore) checkAndRecordSessionSeq(sessionID string, ev protocol.EventEnvelope) bool {
	sid := strings.TrimSpace(sessionID)
	if sid == "" || ev.Seq == 0 {
		return false
	}
	fp := eventEnvelopeFingerprint(ev)
	applied := ps.sessionAppliedSeqs[sid]
	if applied == nil {
		applied = make(map[uint64]uint64)
		ps.sessionAppliedSeqs[sid] = applied
	}
	first, hasFirst := ps.sessionFirstSeq[sid]
	resetDetected := false
	if hasFirst && ev.Seq == first.seq {
		if first.fp == fp {
			return true
		}
		resetDetected = true
	} else if prevFP, exists := applied[ev.Seq]; exists {
		if prevFP == fp {
			return true
		}
		resetDetected = true
	} else if floor := ps.sessionAppliedFloor[sid]; floor > 0 && ev.Seq <= floor {
		return true
	}

	if resetDetected {
		// Sequence reused by a distinct event envelope (remote daemon store wiped/rebuilt):
		// purge stale applied sequence markers >= ev.Seq and recompute high-water mark.
		var recomputedMax uint64
		for seq := range applied {
			if seq >= ev.Seq {
				delete(applied, seq)
			} else if seq > recomputedMax {
				recomputedMax = seq
			}
		}
		if ps.sessionAppliedFloor[sid] >= ev.Seq {
			if ev.Seq > 1 {
				ps.sessionAppliedFloor[sid] = ev.Seq - 1
			} else {
				delete(ps.sessionAppliedFloor, sid)
			}
		}
		if ps.sessionAppliedFloor[sid] > recomputedMax {
			recomputedMax = ps.sessionAppliedFloor[sid]
		}
		if hasFirst && first.seq >= ev.Seq {
			delete(ps.sessionFirstSeq, sid)
		}
		ps.sessionLastProjectedSeq[sid] = recomputedMax
		delete(ps.sessionLatestStatus, sid)
		delete(ps.sessionStatusSeq, sid)
		delete(ps.sessionSyntheticPlaceholder, sid)
		if sess, ok := ps.sessions[sid]; ok && sess.LastSeq >= ev.Seq {
			sess.LastSeq = recomputedMax
			ps.sessions[sid] = sess
		}
		ps.sessionBackfilled[sid] = false
	}

	applied[ev.Seq] = fp
	if curFirst, ok := ps.sessionFirstSeq[sid]; !ok || ev.Seq < curFirst.seq {
		ps.sessionFirstSeq[sid] = seqFingerprint{seq: ev.Seq, fp: fp}
	}
	if len(applied) > maxSessionAppliedSeqWindow {
		ps.compactSessionAppliedSeqs(sid, applied)
	}
	if ev.Seq > ps.sessionLastProjectedSeq[sid] {
		ps.sessionLastProjectedSeq[sid] = ev.Seq
	}
	return false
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
	// so steady-state memory stays O(1) per session regardless of total event count.
	trimCount := len(seqs) - (maxSessionAppliedSeqWindow / 2)
	if trimCount <= 0 {
		return
	}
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
	delete(ps.sessionSyntheticPlaceholder, targetID)
	delete(ps.sessionAppliedSeqs, targetID)
	delete(ps.sessionAppliedFloor, targetID)
	delete(ps.sessionFirstSeq, targetID)
	delete(ps.sessionBackfilled, targetID)
	delete(ps.sessionSawCreate, targetID)
	ps.cleanupSessionTurnTrackers(targetID)
	ps.cleanupSessionPeerState(targetID)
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
	ps.ensureTimeline(sess.ID)

	hasNewerLiveStatus := !forceStatus &&
		ps.sessionStatusSeq[sess.ID] > sess.LastSeq &&
		ps.sessionLatestStatus[sess.ID] != ""

	if hasNewerLiveStatus {
		delete(ps.sessionSyntheticPlaceholder, sess.ID)
		sess.Status = ps.sessionLatestStatus[sess.ID]
		if existing, ok := ps.sessions[sess.ID]; ok && existing.LastSeq > sess.LastSeq {
			sess.LastSeq = existing.LastSeq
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
		if maxProj := ps.sessionLastProjectedSeq[sess.ID]; maxProj > sess.LastSeq {
			sess.LastSeq = maxProj
		}
	}
	ps.sessions[sess.ID] = sess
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

func (ps *projectionStore) needsSessionTimelineBackfill(sessionID string) bool {
	sid := strings.TrimSpace(sessionID)
	if sid == "" {
		return false
	}
	sess, ok := ps.sessions[sid]
	if !ok {
		return false
	}
	if sess.LastSeq > ps.sessionLastProjectedSeq[sid] {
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
	sid := strings.TrimSpace(sessionID)
	if sid == "" || len(events) == 0 {
		return false
	}
	sorted := sortEventsBySeq(events)
	prevMaxSeq := ps.sessionLastProjectedSeq[sid]
	prevSess, hadPrevSess := ps.sessions[sid]
	prevWasPlaceholder := ps.sessionSyntheticPlaceholder[sid]
	authoritativeSeq := prevSess.LastSeq
	sawNewerThanAuthoritative := false

	changed := false
	insertedOlder := false
	for _, ev := range sorted {
		evSID := strings.TrimSpace(ev.SessionID)
		if evSID == "" {
			ev.SessionID = sid
			evSID = sid
		} else if evSID != sid {
			continue
		}
		if ps.isDuplicateSessionEvent(evSID, ev) {
			continue
		}
		if prevMaxSeq > 0 && ev.Seq > 0 && ev.Seq < prevMaxSeq {
			insertedOlder = true
		}
		if hadPrevSess && !prevWasPlaceholder && authoritativeSeq > 0 && ev.Seq > authoritativeSeq {
			sawNewerThanAuthoritative = true
		}
		ps.applyEvent(hostID, ev)
		changed = true
	}

	if hadPrevSess && !prevWasPlaceholder && authoritativeSeq > 0 && !sawNewerThanAuthoritative {
		if curSess, ok := ps.sessions[sid]; ok {
			curSess.Unread = prevSess.Unread
			curSess.Muted = prevSess.Muted
			if prevSess.LastSeq > curSess.LastSeq {
				curSess.LastSeq = prevSess.LastSeq
			}
			ps.sessions[sid] = curSess
		}
	} else if hadPrevSess && prevWasPlaceholder {
		if curSess, ok := ps.sessions[sid]; ok && prevMaxSeq > curSess.LastSeq {
			curSess.LastSeq = prevMaxSeq
			ps.sessions[sid] = curSess
		}
	}

	if insertedOlder {
		seqOrderKey := func(seq uint64) uint64 {
			if seq == 0 {
				return ^uint64(0)
			}
			return seq
		}
		if tl, ok := ps.timelines[sid]; ok && tl != nil {
			sort.SliceStable(tl.Messages, func(i, j int) bool {
				return seqOrderKey(tl.Messages[i].Seq) < seqOrderKey(tl.Messages[j].Seq)
			})
			sort.SliceStable(tl.Thoughts, func(i, j int) bool {
				return seqOrderKey(tl.Thoughts[i].Seq) < seqOrderKey(tl.Thoughts[j].Seq)
			})
			sort.SliceStable(tl.ToolCalls, func(i, j int) bool {
				return seqOrderKey(tl.ToolCalls[i].Seq) < seqOrderKey(tl.ToolCalls[j].Seq)
			})
		}
		if hadPrevSess && ps.sessionLastProjectedSeq[sid] == prevMaxSeq {
			if curSess, ok := ps.sessions[sid]; ok {
				if latest := ps.sessionLatestStatus[sid]; latest != "" {
					curSess.Status = latest
				} else if ps.sessionStatusSeq[sid] == 0 && !prevWasPlaceholder && !ps.sessionSyntheticPlaceholder[sid] {
					curSess.Status = prevSess.Status
				}
				ps.sessions[sid] = curSess
			}
		}
	}
	return changed
}

// applyEvent projects one of the canonical protocol.EventType envelopes into ps.
func (ps *projectionStore) applyEvent(hostID string, ev protocol.EventEnvelope) {
	sid := strings.TrimSpace(ev.SessionID)
	if sid != "" && ev.Seq > 0 {
		if ps.checkAndRecordSessionSeq(sid, ev) {
			return
		}
	}
	if ev.Type == protocol.EventSessionCreated && sid != "" {
		ps.sessionSawCreate[sid] = true
	}

	switch ev.Type {
	case protocol.EventSessionCreated, protocol.EventSessionUpdated:
		var sess protocol.Session
		if decodeSingleOrWrapped(ev.Payload, "session", &sess) == nil && sess.ID != "" {
			if sid == "" && ev.Seq > 0 {
				if ps.checkAndRecordSessionSeq(sess.ID, ev) {
					return
				}
			}
			if ev.Type == protocol.EventSessionCreated {
				ps.sessionSawCreate[sess.ID] = true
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
				ps.evictSessionProjection(sess.ID)
				break
			}
			ps.sessions[sess.ID] = cloneSession(sess)
			if !isHistoricalBackfill {
				delete(ps.sessionSyntheticPlaceholder, sess.ID)
				if sess.Status != "" {
					ps.recordAuthoritativeStatus(sess.ID, ev.Seq, sess.Status)
				}
			}
			tl := ps.ensureTimeline(sess.ID)
			if ev.Type == protocol.EventSessionUpdated && !isHistoricalBackfill {
				if updatedStatus == protocol.SessionStopped || updatedStatus == protocol.SessionIdle {
					tl.LastError = nil
				}
				if updatedStatus == protocol.SessionStopped {
					delete(ps.approvals, sess.ID)
					delete(ps.approvalHosts, sess.ID)
					cur := ps.sessions[sess.ID]
					cur.UnreadApprovals = 0
					ps.sessions[sess.ID] = cur
					clearTimelineStreaming(tl)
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
			isHistorical := ps.isHistoricalStatusEvent(sid, ev.Seq)
			ps.touchSession(sid, hostID, ev.Seq, ev.Timestamp, ev.Type, func(s *protocol.Session) {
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
		if targetSid == "" || strings.TrimSpace(p.QueueID) == "" {
			return
		}
		tl := ps.ensureTimeline(targetSid)
		switch p.Action {
		case "queued":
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
			for i := range tl.Messages {
				if (turnID == "" || tl.Messages[i].TurnID == turnID) && tl.Messages[i].Streaming {
					tl.Messages[i].Streaming = false
				}
			}
			for i := range tl.Thoughts {
				if (turnID == "" || tl.Thoughts[i].TurnID == turnID) && !tl.Thoughts[i].Completed {
					tl.Thoughts[i].Completed = true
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
				prev.DurationMs = p.DurationMs
				if m := strings.TrimSpace(p.Model); m != "" {
					prev.Model = m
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
			sr := strings.ToLower(strings.TrimSpace(p.StopReason))
			nextStatus := protocol.SessionIdle
			if sr == "error" {
				nextStatus = protocol.SessionError
			}
			ps.touchSession(sid, hostID, ev.Seq, ev.Timestamp, ev.Type, func(s *protocol.Session) {
				if !isHistorical {
					s.Status = nextStatus
					if nextStatus != protocol.SessionError && sr != "cancelled" {
						s.Unread = true
					}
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
		idx, resolvedID := findOrScopeTimelineMessage(tl.Messages, ev.TurnID, msgID)
		effectiveTurnID := ev.TurnID
		if idx >= 0 {
			tl.Messages[idx].Content += p.Delta
			tl.Messages[idx].Streaming = true
			if effectiveTurnID == "" {
				effectiveTurnID = tl.Messages[idx].TurnID
			}
			if tl.Messages[idx].Role == protocol.RoleAssistant && tl.Messages[idx].Harness == "" {
				tid := tl.Messages[idx].TurnID
				if tid == "" {
					tid = ev.TurnID
				}
				tl.Messages[idx].Harness = turnHarnessForTimeline(tl, tid)
			}
		} else {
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
				Content:   p.Delta,
				Streaming: true,
				Timestamp: ev.Timestamp,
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
		msgID := p.MessageID
		if msgID == "" {
			msgID = fmt.Sprintf("msg-%d", ev.Seq)
		}
		tl := ps.ensureTimeline(sid)
		idx, resolvedID := findOrScopeTimelineMessage(tl.Messages, ev.TurnID, msgID)
		if idx >= 0 {
			if p.Content != "" {
				tl.Messages[idx].Content = p.Content
			}
			tl.Messages[idx].Streaming = false
			if tl.Messages[idx].Role == protocol.RoleAssistant && tl.Messages[idx].Harness == "" {
				tid := tl.Messages[idx].TurnID
				if tid == "" {
					tid = ev.TurnID
				}
				tl.Messages[idx].Harness = turnHarnessForTimeline(tl, tid)
			}
		} else {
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
				Content:   p.Content,
				Streaming: false,
				Timestamp: ev.Timestamp,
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
		idx, resolvedID := findOrScopeThoughtBlock(tl.Thoughts, ev.TurnID, thID)
		effectiveTurnID := ev.TurnID
		if idx >= 0 {
			tl.Thoughts[idx].Content += p.Delta
			if effectiveTurnID == "" {
				effectiveTurnID = tl.Thoughts[idx].TurnID
			}
			if p.DurationMs > 0 {
				tl.Thoughts[idx].DurationMs = p.DurationMs
			}
			if p.Completed {
				tl.Thoughts[idx].Completed = true
			}
		} else {
			tl.Thoughts = append(tl.Thoughts, ThoughtBlock{
				ThoughtID:  resolvedID,
				Seq:        ev.Seq,
				TurnID:     ev.TurnID,
				Content:    p.Delta,
				DurationMs: p.DurationMs,
				Completed:  p.Completed,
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
		p.FilePaths = slices.Clone(p.FilePaths)
		tl := ps.ensureTimeline(sid)
		if p.EntryID != "" {
			idx := slices.IndexFunc(tl.WorkLog, func(w protocol.WorkLogPayload) bool {
				return w.EntryID == p.EntryID
			})
			if idx >= 0 {
				if p.TurnID == "" {
					p.TurnID = tl.WorkLog[idx].TurnID
				}
				tl.WorkLog[idx] = p
				ps.touchSession(sid, hostID, ev.Seq, ev.Timestamp, ev.Type, nil)
				return
			}
		}
		tl.WorkLog = append(tl.WorkLog, p)
		ps.touchSession(sid, hostID, ev.Seq, ev.Timestamp, ev.Type, nil)

	case protocol.EventToolCallStarted:
		var p protocol.ToolCallPayload
		if err := json.Unmarshal(ev.Payload, &p); err != nil || sid == "" {
			return
		}
		tl := ps.ensureTimeline(sid)
		tc := ToolCallState{
			ToolCallID: p.ToolCallID,
			Seq:        ev.Seq,
			TurnID:     ev.TurnID,
			Name:       p.Name,
			Kind:       p.Kind,
			Input:      boundProjectedToolInput(p.Input, maxProjectedToolInputBytes),
			Locations:  slices.Clone(p.Locations),
			Status:     p.Status,
			Timestamp:  ev.Timestamp,
		}
		idx := slices.IndexFunc(tl.ToolCalls, func(existing ToolCallState) bool {
			return p.ToolCallID != "" && existing.ToolCallID == p.ToolCallID
		})
		if idx >= 0 {
			tl.ToolCalls[idx] = tc
		} else {
			tl.ToolCalls = append(tl.ToolCalls, tc)
		}
		ps.recordTurnToolActivity(sid, ev.TurnID, ev.Timestamp)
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
		idx := slices.IndexFunc(tl.ToolCalls, func(existing ToolCallState) bool {
			return p.ToolCallID != "" && existing.ToolCallID == p.ToolCallID
		})
		if idx >= 0 {
			tl.ToolCalls[idx].Output = appendBoundedToolOutput(tl.ToolCalls[idx].Output, p.OutputDelta, maxProjectedToolOutputRunes)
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
		toolTurnID := ev.TurnID
		if toolTurnID == "" && idx >= 0 {
			toolTurnID = tl.ToolCalls[idx].TurnID
		}
		ps.recordTurnToolActivity(sid, toolTurnID, ev.Timestamp)
		ps.touchSession(sid, hostID, ev.Seq, ev.Timestamp, ev.Type, nil)

	case protocol.EventDiffUpdated:
		var p protocol.DiffUpdatedPayload
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return
		}
		p.Files = cloneDiffFileStats(p.Files)
		wtID := strings.TrimSpace(p.WorktreeID)
		p.WorktreeID = wtID
		if sid != "" {
			ps.diffs[sid] = p
		}
		if wtID != "" {
			ps.diffs[wtID] = cloneDiffPayload(p)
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
		ps.removeApprovalByID(targetSid, res.ApprovalID)
		if targetSid != "" {
			isCancelledFallback := res.Decision == protocol.DecisionDeny &&
				(res.Note == "cancelled" || res.Note == "context_cancelled" || res.Note == "daemon_shutdown")
			isHistorical := ps.isHistoricalStatusEvent(targetSid, ev.Seq)
			becameRunning := false
			ps.touchSession(targetSid, hostID, ev.Seq, ev.Timestamp, ev.Type, func(s *protocol.Session) {
				remaining := len(ps.approvals[targetSid])
				s.UnreadApprovals = remaining
				if !isHistorical && remaining == 0 && s.Status == protocol.SessionWaitingApproval && !isCancelledFallback {
					s.Status = protocol.SessionRunning
					becameRunning = true
				}
			})
			if becameRunning {
				ps.recordAuthoritativeStatus(targetSid, ev.Seq, protocol.SessionRunning)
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
		tl.LastError = &cp
		isHistorical := ps.isHistoricalStatusEvent(sid, ev.Seq)
		ps.touchSession(sid, hostID, ev.Seq, ev.Timestamp, ev.Type, func(s *protocol.Session) {
			if !isHistorical && !p.Recoverable {
				s.Status = protocol.SessionError
			}
		})
		if !isHistorical && !p.Recoverable {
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

	case protocol.EventPeerPolicyUpdated:
		var p protocol.PeerPolicyUpdatedPayload
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return
		}
		ps.setPeerPolicy(hostID, p.ProjectID, p.Policy)
	}
}

func (ps *projectionStore) projectPeerMessage(envelopeSessionID string, msg protocol.PeerMessage) {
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

	for targetSID := range targets {
		tl := ps.ensureTimeline(targetSID)
		upsertPeerMessage(tl, cp)
	}
}

func upsertPeerMessage(tl *SessionTimeline, msg protocol.PeerMessage) {
	cp := clonePeerMessage(msg)
	if cp.ID != "" {
		if idx := slices.IndexFunc(tl.PeerMessages, func(existing protocol.PeerMessage) bool {
			return existing.ID == cp.ID
		}); idx >= 0 {
			tl.PeerMessages[idx] = cp
			sortPeerMessages(tl.PeerMessages)
			return
		}
	}
	tl.PeerMessages = append(tl.PeerMessages, cp)
	sortPeerMessages(tl.PeerMessages)
}

func sortPeerMessages(list []protocol.PeerMessage) {
	if len(list) <= 1 {
		return
	}
	sort.SliceStable(list, func(i, j int) bool {
		if !list[i].CreatedAt.Equal(list[j].CreatedAt) {
			return list[i].CreatedAt.Before(list[j].CreatedAt)
		}
		if list[i].DeliveredSeq != list[j].DeliveredSeq {
			return list[i].DeliveredSeq < list[j].DeliveredSeq
		}
		return list[i].ID < list[j].ID
	})
}

func (ps *projectionStore) setPeerPresences(projectID string, peers []protocol.PeerPresence) {
	projID := strings.TrimSpace(projectID)
	if projID != "" {
		for sid, existing := range ps.peerPresences {
			if strings.TrimSpace(existing.ProjectID) == projID {
				delete(ps.peerPresences, sid)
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
	}
}

func (ps *projectionStore) setPeerOverlaps(projectID string, overlaps []protocol.FileOverlap) {
	projID := strings.TrimSpace(projectID)
	if projID == "" {
		return
	}
	if len(overlaps) == 0 {
		delete(ps.peerOverlaps, projID)
		return
	}
	cloned := make([]protocol.FileOverlap, len(overlaps))
	for i, ov := range overlaps {
		cp := cloneFileOverlap(ov)
		if strings.TrimSpace(cp.ProjectID) == "" {
			cp.ProjectID = projID
		}
		cloned[i] = cp
	}
	sortFileOverlaps(cloned)
	ps.peerOverlaps[projID] = cloned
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
		}
	}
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
			return
		}
	}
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
		s.Status = protocol.SessionRunning
		statusChanged = true
	}
	ps.sessions[sessionID] = s
	if statusChanged && (ps.sessionLatestStatus[sessionID] != "" || count > 0) {
		ps.sessionLatestStatus[sessionID] = s.Status
	}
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
	ps.syncSessionApprovalState(sessionID)
}

func (ps *projectionStore) replaceApprovalsForHost(hostID string, list []protocol.ApprovalRequest) {
	for sid := range ps.approvals {
		sess, hasSess := ps.sessions[sid]
		if ps.approvalHosts[sid] == hostID || (hasSess && sess.HostID == hostID) {
			delete(ps.approvals, sid)
			delete(ps.approvalHosts, sid)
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
				continue
			}
		}
		ps.approvals[cp.SessionID] = append(cur, cp)
		if hostID != "" {
			ps.approvalHosts[cp.SessionID] = hostID
		}
	}

	for sid, sess := range ps.sessions {
		if sess.HostID == hostID || ps.approvalHosts[sid] == hostID {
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
}

func (ps *projectionStore) snapshot(hosts []HostState) StateSnapshot {
	clonedHosts := make([]HostState, len(hosts))
	for i, hs := range hosts {
		clonedHosts[i] = cloneHostState(hs)
	}

	projects := make([]protocol.Project, 0, len(ps.projects))
	for _, p := range ps.projects {
		projects = append(projects, p)
	}
	sort.Slice(projects, func(i, j int) bool {
		if projects[i].HostID != projects[j].HostID {
			return projects[i].HostID < projects[j].HostID
		}
		return projects[i].ID < projects[j].ID
	})

	worktrees := make(map[string][]protocol.WorktreeInfo, len(ps.worktrees))
	for pid, list := range ps.worktrees {
		worktrees[pid] = cloneNonNilSlice(list)
	}

	branches := make(map[string][]protocol.BranchRef, len(ps.branches))
	for pid, list := range ps.branches {
		branches[pid] = cloneNonNilSlice(list)
	}

	worktreeFiles := make(map[string][]string, len(ps.worktreeFiles))
	for k, files := range ps.worktreeFiles {
		worktreeFiles[k] = cloneNonNilSlice(files)
	}

	sessions := make(map[string]protocol.Session, len(ps.sessions))
	for sid, s := range ps.sessions {
		sessions[sid] = cloneSession(s)
	}

	sessionCommands := make(map[string][]protocol.SlashCommand, len(ps.sessionCommands))
	for sid, cmds := range ps.sessionCommands {
		sessionCommands[sid] = cloneSlashCommands(cmds)
	}

	timelines := make(map[string]*SessionTimeline, len(ps.timelines))
	for sid, tl := range ps.timelines {
		if tl == nil {
			continue
		}
		timelines[sid] = cloneTimeline(tl)
	}

	diffs := make(map[string]protocol.DiffUpdatedPayload, len(ps.diffs))
	for k, d := range ps.diffs {
		diffs[k] = cloneDiffPayload(d)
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

func cloneHostState(hs HostState) HostState {
	cp := hs
	cp.LastError = cloneRPCError(hs.LastError)
	cp.Harnesses = cloneHarnesses(hs.Harnesses)
	return cp
}

func cloneSession(s protocol.Session) protocol.Session {
	cp := s
	if s.SourceContext != nil {
		sc := *s.SourceContext
		cp.SourceContext = &sc
	}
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
	return merged
}

func findOrScopeTimelineMessage(messages []TimelineMessage, turnID, msgID string) (int, string) {
	if turnID == "" {
		idx := slices.IndexFunc(messages, func(m TimelineMessage) bool {
			return m.ID == msgID
		})
		return idx, msgID
	}

	scopedID := turnID + ":" + msgID
	for i := range messages {
		m := messages[i]
		if m.TurnID == turnID && (m.ID == msgID || m.ID == scopedID) {
			return i, m.ID
		}
		if m.TurnID == "" && m.ID == msgID {
			return i, m.ID
		}
	}
	for i := range messages {
		m := messages[i]
		if m.ID == msgID && m.TurnID != "" && m.TurnID != turnID {
			return -1, scopedID
		}
	}
	return -1, msgID
}

func findOrScopeThoughtBlock(thoughts []ThoughtBlock, turnID, thoughtID string) (int, string) {
	if turnID == "" {
		idx := slices.IndexFunc(thoughts, func(t ThoughtBlock) bool {
			return t.ThoughtID == thoughtID
		})
		return idx, thoughtID
	}

	scopedID := turnID + ":" + thoughtID
	for i := range thoughts {
		t := thoughts[i]
		if t.TurnID == turnID && (t.ThoughtID == thoughtID || t.ThoughtID == scopedID) {
			return i, t.ThoughtID
		}
		if t.TurnID == "" && t.ThoughtID == thoughtID {
			return i, t.ThoughtID
		}
	}
	for i := range thoughts {
		t := thoughts[i]
		if t.ThoughtID == thoughtID && t.TurnID != "" && t.TurnID != turnID {
			return -1, scopedID
		}
	}
	return -1, thoughtID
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

func cloneTimeline(tl *SessionTimeline) *SessionTimeline {
	if tl == nil {
		return nil
	}
	cp := &SessionTimeline{
		SessionID:  tl.SessionID,
		Messages:   make([]TimelineMessage, len(tl.Messages)),
		Thoughts:   cloneNonNilSlice(tl.Thoughts),
		WorkLog:    make([]protocol.WorkLogPayload, len(tl.WorkLog)),
		ToolCalls:  make([]ToolCallState, len(tl.ToolCalls)),
		Optimistic: make([]OptimisticMessage, len(tl.Optimistic)),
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
		mCopy.Attachments = slices.Clone(m.Attachments)
		mCopy.Annotations = slices.Clone(m.Annotations)
		cp.Messages[i] = mCopy
	}
	for i, w := range tl.WorkLog {
		wCopy := w
		wCopy.FilePaths = slices.Clone(w.FilePaths)
		cp.WorkLog[i] = wCopy
	}
	for i, tc := range tl.ToolCalls {
		tcCopy := tc
		tcCopy.Input = bytes.Clone(tc.Input)
		tcCopy.Locations = slices.Clone(tc.Locations)
		cp.ToolCalls[i] = tcCopy
	}
	if len(cp.ToolCalls) > 0 || len(cp.WorkLog) > 0 {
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
