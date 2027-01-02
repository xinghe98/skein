package client

import (
	"bytes"
	"fmt"
	"maps"
	"math"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/xinghe98/skein/pkg/protocol"
)

// Default thresholds shared across desktop and mobile presenter projections.
const (
	DefaultAttentionReadyLimit = 12
	DefaultRankedFilesLimit    = 30
	DefaultRankedSessionsLimit = 12
	DefaultPlanMaxUnwindowed   = 6
	DefaultPlanWindowSize      = 3
)

// TimelineRenderKind identifies the discriminated union variant of a TimelineRenderItem.
type TimelineRenderKind string

const (
	TimelineKindUser          TimelineRenderKind = "user"
	TimelineKindAssistantTurn TimelineRenderKind = "assistant_turn"
	TimelineKindSystem        TimelineRenderKind = "system"
	TimelineKindPeer          TimelineRenderKind = "peer"
	TimelineKindOptimistic    TimelineRenderKind = "optimistic"
	TimelineKindSessionError  TimelineRenderKind = "session_error"
)

// Attention reason kinds surfaced on NeedsYou entries.
const (
	AttentionReasonApproval = "approval"
	AttentionReasonError    = "error"
)

// Linear merge strategies and validation error codes.
const (
	MergeStrategySquash    = "squash"
	MergeStrategyRebaseFF  = "rebase_ff"
	MergeErrNone           = ""
	MergeErrEmpty          = "empty"
	MergeErrBareMergeTitle = "bare_merge_title"
)

// LiveActivityStatus constants exposed to iOS ActivityKit and Android Live Updates.
const (
	LiveStatusWaitingApproval   = "waiting_approval"
	LiveStatusRunning           = "running"
	LiveStatusWaitingBackground = "waiting_background"
	LiveStatusIdle              = "idle"
	LiveStatusError             = "error"
)

// LiveActivityPhase constants for multi-row Android Live Updates /
// ColorOS Fluid Cloud and iOS Dynamic Island cards.
const (
	LivePhaseRunning           = "running"
	LivePhaseWaitingApproval   = "waiting_for_approval"
	LivePhaseWaitingInput      = "waiting_for_input"
	LivePhaseWaitingBackground = "waiting_background"
	LivePhaseCompleted         = "completed"
	LivePhaseFailed            = "failed"
)

const maxLiveActivityRows = 5

// TimelineRenderItem is the canonical cross-platform display item produced by
// BuildInterleavedTimeline for desktop and mobile transcript renderers.
type TimelineRenderItem struct {
	Key                    string                        `json:"key"`
	Kind                   TimelineRenderKind            `json:"kind"`
	TurnID                 string                        `json:"turn_id,omitempty"`
	Harness                protocol.HarnessKind          `json:"harness,omitempty"`
	Message                *TimelineMessage              `json:"message,omitempty"`
	Thoughts               []ThoughtBlock                `json:"thoughts,omitempty"`
	ToolCalls              []ToolCallState               `json:"tool_calls,omitempty"`
	ActiveToolCalls        []ToolCallState               `json:"active_tool_calls,omitempty"`
	CompletedToolCalls     []ToolCallState               `json:"completed_tool_calls,omitempty"`
	PinnedSubagents        []protocol.WorkLogPayload     `json:"pinned_subagents,omitempty"`
	RegularWorkLogs        []protocol.WorkLogPayload     `json:"regular_work_logs,omitempty"`
	IsStreaming            bool                          `json:"is_streaming,omitempty"`
	IsSyntheticPlaceholder bool                          `json:"is_synthetic_placeholder,omitempty"`
	ShowDiffSummary        bool                          `json:"show_diff_summary,omitempty"`
	DiffFilesCount         int                           `json:"diff_files_count,omitempty"`
	DiffAdditions          int                           `json:"diff_additions,omitempty"`
	DiffDeletions          int                           `json:"diff_deletions,omitempty"`
	StopReason             string                        `json:"stop_reason,omitempty"`
	TurnMetrics            *TurnMetrics                  `json:"turn_metrics,omitempty"`
	PeerMessage            *protocol.PeerMessage         `json:"peer_message,omitempty"`
	PeerTrigger            *PeerTurnTrigger              `json:"peer_trigger,omitempty"`
	PeerDirection          PeerDirection                 `json:"peer_direction,omitempty"`
	PeerWokeTurn           bool                          `json:"peer_woke_turn,omitempty"`
	PeerSteeredTurn        bool                          `json:"peer_steered_turn,omitempty"`
	PeerReplySender        string                        `json:"peer_reply_sender,omitempty"`
	PeerReplyPreview       string                        `json:"peer_reply_preview,omitempty"`
	Optimistic             *OptimisticMessage            `json:"optimistic,omitempty"`
	SessionError           *protocol.SessionErrorPayload `json:"session_error,omitempty"`
}

// AttentionEntry represents one triage row in BuildAttentionBuckets.
type AttentionEntry struct {
	SessionID       string                 `json:"session_id"`
	HostID          string                 `json:"host_id"`
	ProjectID       string                 `json:"project_id"`
	ProjectName     string                 `json:"project_name"`
	Title           string                 `json:"title,omitempty"`
	Harness         protocol.HarnessKind   `json:"harness,omitempty"`
	Status          protocol.SessionStatus `json:"status,omitempty"`
	SourceBranch    string                 `json:"source_branch"`
	ReasonKind      string                 `json:"reason_kind,omitempty"`
	ReasonSummary   string                 `json:"reason_summary,omitempty"`
	RiskBoundary    string                 `json:"risk_boundary,omitempty"`
	UnreadApprovals int                    `json:"unread_approvals"`
	OverlapCount    int                    `json:"overlap_count"`
	Additions       int                    `json:"additions"`
	Deletions       int                    `json:"deletions"`
	UpdatedAt       time.Time              `json:"updated_at"`
	WaitingSince    *time.Time             `json:"waiting_since,omitempty"`
	WorkingSince    *time.Time             `json:"working_since,omitempty"`
	LastCompletedAt *time.Time             `json:"last_completed_at,omitempty"`
	Unread          bool                   `json:"unread,omitempty"`
	Muted           bool                   `json:"muted,omitempty"`
}

// AttentionBuckets partitions active sessions by attention priority for desktop
// and mobile triage sidebars.
type AttentionBuckets struct {
	NeedsYou []AttentionEntry `json:"needs_you"`
	Working  []AttentionEntry `json:"working"`
	Ready    []AttentionEntry `json:"ready"`
	Settled  []AttentionEntry `json:"settled"`
}

// MergeValidationResult reports linear merge commit-message policy validation
// along with a conventional default commit title.
type MergeValidationResult struct {
	Valid        bool   `json:"valid"`
	ErrorCode    string `json:"error_code"`
	DefaultTitle string `json:"default_title"`
}

// RankedFileCandidate represents one scored file match returned by RankWorktreeFiles.
type RankedFileCandidate struct {
	Path     string `json:"path"`
	Modified bool   `json:"modified"`
	Score    int    `json:"score"`
}

// RankedSessionCandidate represents one scored sibling session match returned by RankProjectSessions.
type RankedSessionCandidate struct {
	SessionID    string                 `json:"session_id"`
	ProjectID    string                 `json:"project_id"`
	Title        string                 `json:"title"`
	Harness      protocol.HarnessKind   `json:"harness"`
	Status       protocol.SessionStatus `json:"status"`
	Branch       string                 `json:"branch,omitempty"`
	ActiveTool   string                 `json:"active_tool,omitempty"`
	TouchedCount int                    `json:"touched_count,omitempty"`
	Score        int                    `json:"score"`
}

// LiveActivityRow represents one prioritized session row rendered in
// multi-row Android Live Updates / ColorOS Fluid Cloud and iOS Dynamic Island cards.
type LiveActivityRow struct {
	SessionID       string               `json:"session_id"`
	HostName        string               `json:"host_name,omitempty"`
	ProjectName     string               `json:"project_name,omitempty"`
	Title           string               `json:"title"`
	Harness         protocol.HarnessKind `json:"harness,omitempty"`
	Phase           string               `json:"phase"`
	UpdatedAtUnixMs int64                `json:"updated_at_unix_ms,omitempty"`
}

// LiveActivitySnapshot is the unified live-surface projection consumed by iOS
// ActivityKit (Dynamic Island / Lock Screen) and Android Live Updates.
type LiveActivitySnapshot struct {
	Active                bool                 `json:"active"`
	SessionID             string               `json:"session_id"`
	HostName              string               `json:"host_name"`
	ProjectName           string               `json:"project_name"`
	Title                 string               `json:"title"`
	Harness               protocol.HarnessKind `json:"harness"`
	Status                string               `json:"status"`
	ActiveTool            string               `json:"active_tool"`
	PlanDone              int                  `json:"plan_done"`
	PlanTotal             int                  `json:"plan_total"`
	PlanCurrentStep       string               `json:"plan_current_step"`
	PendingApprovalCount  int                  `json:"pending_approval_count"`
	TopApprovalBoundary   string               `json:"top_approval_boundary"`
	TopApprovalSummary    string               `json:"top_approval_summary"`
	RunningSessionCount   int                  `json:"running_session_count"`
	UpdatedAtUnixMs       int64                `json:"updated_at_unix_ms"`
	Rows                  []LiveActivityRow    `json:"rows,omitempty"`
	ActiveCount           int                  `json:"active_count,omitempty"`
	AttentionCount        int                  `json:"attention_count,omitempty"`
	FailedCount           int                  `json:"failed_count,omitempty"`
	BackgroundCount       int                  `json:"background_count,omitempty"`
	BackgroundKind        string               `json:"background_kind,omitempty"`
	BackgroundStartedAtMs int64                `json:"background_started_at_ms,omitempty"`
	PrimaryPhase          string               `json:"primary_phase,omitempty"`
}

// IsToolCallActive reports whether a tool call or worklog status represents in-flight work.
func IsToolCallActive(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "", "running", "pending", "in_progress":
		return true
	default:
		return false
	}
}

// SyncProgressPercent computes the integer percentage [0, 100] of an event-log
// catch-up replay from localSeq toward targetSeq. It returns (0, false) when
// targetSeq is 0 (target unknown yet), returns (100, true) once localSeq >=
// targetSeq, and caps in-progress values (localSeq < targetSeq) at 99 so an
// unfinished sync never falsely reports 100%.
func SyncProgressPercent(localSeq, targetSeq uint64) (int, bool) {
	if targetSeq == 0 {
		return 0, false
	}
	if localSeq >= targetSeq {
		return 100, true
	}
	var pct uint64
	if localSeq <= math.MaxUint64/100 {
		pct = (localSeq * 100) / targetSeq
	} else {
		pct = localSeq / (targetSeq / 100)
	}
	if pct > 99 {
		pct = 99
	}
	return int(pct), true
}

type indexedTimelineEntry struct {
	item TimelineRenderItem
	seq  uint64
	ts   time.Time
}

// BuildInterleavedTimeline projects a SessionTimeline into an ordered, deterministic
// sequence of TimelineRenderItem values enforcing all 4 cross-platform invariants:
//  1. Multi-turn interleaving by turn_id / seq with per-turn harness identity.
//  2. Turn 2+ synthetic streaming placeholder when thoughts/tools/worklog arrive after a
//     user turn before the assistant's first message delta, never attaching to a prior turn.
//  3. Subagent worklogs split into pinned_subagents and active tool calls split into
//     active_tool_calls so they stay visible while completed tools remain folded.
//  4. PeerMessages interleaved via chronological / delivered_seq two-pointer merge, and
//     diff summary counters attached to the latest assistant turn block.
func BuildInterleavedTimeline(
	tl *SessionTimeline,
	sessionHarness protocol.HarnessKind,
	diff *protocol.DiffUpdatedPayload,
	isSessionRunning bool,
) []TimelineRenderItem {
	if tl == nil {
		return []TimelineRenderItem{}
	}

	orderedMessages := orderMessagesForPresenter(tl.Messages)
	orderedThoughts := orderThoughtsForPresenter(tl.Thoughts)
	orderedTools := orderToolCallsForPresenter(tl.ToolCalls)

	thoughtsByTurn := make(map[string]*turnSeqBucket[ThoughtBlock])
	var thoughtTurnOrder []string
	var unkeyedThoughts []ThoughtBlock
	for _, tb := range orderedThoughts {
		if tid := strings.TrimSpace(tb.TurnID); tid != "" {
			b, exists := thoughtsByTurn[tid]
			if !exists {
				b = &turnSeqBucket[ThoughtBlock]{seqOf: func(x ThoughtBlock) uint64 { return x.Seq }}
				thoughtsByTurn[tid] = b
				thoughtTurnOrder = append(thoughtTurnOrder, tid)
			}
			b.items = append(b.items, tb)
		} else {
			unkeyedThoughts = append(unkeyedThoughts, tb)
		}
	}

	toolsByTurn := make(map[string]*turnSeqBucket[ToolCallState])
	toolTurnByID := make(map[string]string, len(orderedTools))
	toolSeqByID := make(map[string]uint64, len(orderedTools))
	var toolTurnOrder []string
	var unkeyedTools []ToolCallState
	for _, tc := range orderedTools {
		if tcID := strings.TrimSpace(tc.ToolCallID); tcID != "" {
			if tc.Seq > 0 {
				toolSeqByID[tcID] = tc.Seq
			}
			if tid := strings.TrimSpace(tc.TurnID); tid != "" {
				toolTurnByID[tcID] = tid
			}
		}
		if tid := strings.TrimSpace(tc.TurnID); tid != "" {
			b, exists := toolsByTurn[tid]
			if !exists {
				b = &turnSeqBucket[ToolCallState]{seqOf: func(x ToolCallState) uint64 { return x.Seq }}
				toolsByTurn[tid] = b
				toolTurnOrder = append(toolTurnOrder, tid)
			}
			b.items = append(b.items, tc)
		} else {
			unkeyedTools = append(unkeyedTools, tc)
		}
	}

	workLogEffectiveSeq := func(wl protocol.WorkLogPayload) uint64 {
		if wl.Seq > 0 {
			return wl.Seq
		}
		if id := strings.TrimSpace(wl.EntryID); id != "" {
			return toolSeqByID[id]
		}
		return 0
	}
	workLogsByTurn := make(map[string]*turnSeqBucket[protocol.WorkLogPayload])
	var workLogTurnOrder []string
	var unkeyedWorkLogs []protocol.WorkLogPayload
	for _, wl := range tl.WorkLog {
		tid := strings.TrimSpace(wl.TurnID)
		if tid == "" {
			if id := strings.TrimSpace(wl.EntryID); id != "" {
				tid = toolTurnByID[id]
			}
		}
		if tid != "" {
			b, exists := workLogsByTurn[tid]
			if !exists {
				b = &turnSeqBucket[protocol.WorkLogPayload]{seqOf: workLogEffectiveSeq}
				workLogsByTurn[tid] = b
				workLogTurnOrder = append(workLogTurnOrder, tid)
			}
			b.items = append(b.items, wl)
		} else {
			unkeyedWorkLogs = append(unkeyedWorkLogs, wl)
		}
	}

	harnessByTurn := make(map[string]protocol.HarnessKind)
	turnHasNonFillerAssistant := make(map[string]bool)
	turnHasSteer := make(map[string]bool)
	for _, msg := range orderedMessages {
		tid := strings.TrimSpace(msg.TurnID)
		if tid == "" {
			continue
		}
		if msg.Harness != "" {
			harnessByTurn[tid] = msg.Harness
		}
		switch msg.Role {
		case protocol.RoleUser:
			if msg.Steered {
				turnHasSteer[tid] = true
			}
		case protocol.RoleAssistant:
			if len(msg.Attachments) > 0 || len(msg.Annotations) > 0 || !IsDegenerateToolFillerText(msg.Content) {
				turnHasNonFillerAssistant[tid] = true
			}
		}
	}

	isTurnCompleted := func(turnID string) bool {
		tid := strings.TrimSpace(turnID)
		if tid == "" || len(tl.Turns) == 0 {
			return false
		}
		summary, ok := tl.Turns[tid]
		return ok && summary.Completed
	}

	// Filter out degenerate filler assistant messages (e.g. standalone "." or "\n"
	// emitted before tool calls by kimi/deepseek/grok gateways) before lookahead
	// scanning so their thoughts and tools fold into unified activity cards rather
	// than fragmenting into repeated "." cards with export chips.
	if len(orderedMessages) > 0 {
		filtered := make([]TimelineMessage, 0, len(orderedMessages))
		for _, msg := range orderedMessages {
			tid := strings.TrimSpace(msg.TurnID)
			turnHasToolsOrWL := (tid != "" && (toolsByTurn[tid] != nil || workLogsByTurn[tid] != nil)) ||
				(tid == "" && (len(unkeyedTools) > 0 || len(unkeyedWorkLogs) > 0))
			turnHasThoughts := (tid != "" && thoughtsByTurn[tid] != nil) ||
				(tid == "" && len(unkeyedThoughts) > 0)
			isTurnRunning := tid != "" && isSessionRunning && !isTurnCompleted(tid)
			if IsTransparentFillerAssistantMessage(
				msg,
				turnHasToolsOrWL,
				turnHasThoughts,
				tid != "" && turnHasNonFillerAssistant[tid],
				tid != "" && turnHasSteer[tid],
				isTurnRunning,
			) {
				continue
			}
			filtered = append(filtered, msg)
		}
		orderedMessages = filtered
	}

	// Pre-scan per-message lookahead inside each turnID so completed assistant
	// segments never swallow thoughts/tools/worklogs occurring after a steer
	// barrier or belonging to a later assistant segment.
	nextSteerSeqAfter := make([]uint64, len(orderedMessages))
	hasLaterAssistantInTurn := make([]bool, len(orderedMessages))
	seenSteerSeqByTurn := make(map[string]uint64)
	seenAsstByTurn := make(map[string]bool)
	for i := len(orderedMessages) - 1; i >= 0; i-- {
		m := orderedMessages[i]
		tid := strings.TrimSpace(m.TurnID)
		if tid == "" {
			continue
		}
		nextSteerSeqAfter[i] = seenSteerSeqByTurn[tid]
		hasLaterAssistantInTurn[i] = seenAsstByTurn[tid]
		switch m.Role {
		case protocol.RoleUser:
			if m.Steered && m.Seq > 0 {
				seenSteerSeqByTurn[tid] = m.Seq
			}
		case protocol.RoleAssistant:
			seenAsstByTurn[tid] = true
		}
	}

	synthCountByTurn := make(map[string]int)
	assistantTurnSeen := make(map[string]bool)
	normalEntries := make([]indexedTimelineEntry, 0, len(orderedMessages)+2)
	lastAssistantIdx := -1
	lastUserIdx := -1
	lastUserTurnID := ""
	lastActiveTurnID := ""
	var lastUserHarness protocol.HarnessKind
	var lastUserSeq uint64
	var lastUserTS time.Time
	pendingUserTurnID := ""

	type pendingPeerWakeState struct {
		turnID  string
		keySeed string
		harness protocol.HarnessKind
		trigger *PeerTurnTrigger
	}
	var pendingPeerWake *pendingPeerWakeState

	knownPeerByID := make(map[string]protocol.PeerMessage, len(tl.PeerMessages))
	for _, pm := range tl.PeerMessages {
		if id := strings.TrimSpace(pm.ID); id != "" {
			knownPeerByID[id] = pm
		}
	}
	peerTriggerByTurn := make(map[string]*PeerTurnTrigger)
	wokePeerIDs := make(map[string]bool)
	steeredPeerIDs := make(map[string]bool)
	triggerSeqByPeerID := make(map[string]uint64)
	triggerTSByPeerID := make(map[string]time.Time)
	var syntheticPeerEntries []indexedTimelineEntry

	emitSyntheticAssistantForTurn := func(turnID string, maxSeq uint64, takeAll bool, settledByBarrier bool) {
		tid := strings.TrimSpace(turnID)
		if tid == "" {
			return
		}
		var turnThoughts []ThoughtBlock
		if b := thoughtsByTurn[tid]; b != nil {
			turnThoughts = slices.Clone(b.drain(maxSeq, takeAll))
		}
		var turnTools []ToolCallState
		if b := toolsByTurn[tid]; b != nil {
			turnTools = cloneToolCallSlice(b.drain(maxSeq, takeAll))
		}
		var turnWorkLogs []protocol.WorkLogPayload
		if b := workLogsByTurn[tid]; b != nil {
			turnWorkLogs = b.drain(maxSeq, takeAll)
		}
		if len(turnThoughts) == 0 && len(turnTools) == 0 && len(turnWorkLogs) == 0 {
			return
		}

		activeTools, completedTools := splitToolCallsByActivity(turnTools)
		pinnedSubagents, regularWorkLogs, hasActiveWorkLog := splitWorkLogs(turnWorkLogs)
		resolvedHarness := resolveHarness(harnessByTurn[tid], sessionHarness)
		streaming := hasUncompletedThought(turnThoughts) ||
			len(activeTools) > 0 ||
			hasActiveWorkLog ||
			(!settledByBarrier && isSessionRunning && !isTurnCompleted(tid))

		wlSeq := uint64(0)
		for _, wl := range turnWorkLogs {
			if s := workLogEffectiveSeq(wl); s > 0 && (wlSeq == 0 || s < wlSeq) {
				wlSeq = s
			}
		}
		seq := minPositiveSeq(minPositiveSeq(firstThoughtSeq(turnThoughts), firstToolSeq(turnTools)), wlSeq)
		ts := earliestNonZeroTime(firstThoughtTime(turnThoughts), firstToolTime(turnTools))

		assistantTurnSeen[tid] = true
		segIdx := synthCountByTurn[tid]
		synthCountByTurn[tid] = segIdx + 1
		key := fmt.Sprintf("asst-pending-%s-%s", tl.SessionID, tid)
		if segIdx > 0 {
			key = fmt.Sprintf("asst-pending-%s-%s-seg-%d", tl.SessionID, tid, segIdx)
		}

		block := TimelineRenderItem{
			Key:                    key,
			Kind:                   TimelineKindAssistantTurn,
			TurnID:                 tid,
			Harness:                resolvedHarness,
			Thoughts:               turnThoughts,
			ToolCalls:              turnTools,
			ActiveToolCalls:        activeTools,
			CompletedToolCalls:     completedTools,
			PinnedSubagents:        pinnedSubagents,
			RegularWorkLogs:        regularWorkLogs,
			IsStreaming:            streaming,
			IsSyntheticPlaceholder: true,
			PeerTrigger:            clonePeerTurnTrigger(peerTriggerByTurn[tid]),
		}
		if pendingPeerWake != nil && (pendingPeerWake.turnID == "" || pendingPeerWake.turnID == tid) {
			pendingPeerWake = nil
		}
		lastAssistantIdx = len(normalEntries)
		normalEntries = append(normalEntries, indexedTimelineEntry{item: block, seq: seq, ts: ts})
	}

	for idx, msg := range orderedMessages {
		stableMsgKey := strings.TrimSpace(msg.ID)
		if stableMsgKey == "" {
			stableMsgKey = fmt.Sprintf("%s-%d-%d", tl.SessionID, msg.Seq, idx)
		}
		msgCopy := cloneTimelineMessage(msg)

		switch msg.Role {
		case protocol.RoleUser:
			tid := strings.TrimSpace(msg.TurnID)
			if msg.Steered {
				// Flush any thoughts/tools/worklogs that happened BEFORE this steer barrier
				// so pre-steer activity stays above the steer bubble and post-steer activity
				// renders live below it.
				if tid != "" && msg.Seq > 0 {
					emitSyntheticAssistantForTurn(tid, msg.Seq, false, true)
				}
				if tid != "" {
					lastActiveTurnID = tid
				}
			} else {
				if strings.TrimSpace(pendingUserTurnID) != "" && strings.TrimSpace(pendingUserTurnID) != tid {
					emitSyntheticAssistantForTurn(pendingUserTurnID, 0, true, true)
				}
				if lastActiveTurnID != "" && lastActiveTurnID != tid && lastActiveTurnID != strings.TrimSpace(pendingUserTurnID) {
					emitSyntheticAssistantForTurn(lastActiveTurnID, 0, true, true)
				}
				if tid != "" {
					lastActiveTurnID = tid
				}
			}
			if trigger, isPeer := ParsePeerTurnPrompt(msg.Content, msg.Steered); isPeer {
				peerID := strings.TrimSpace(trigger.MessageID)
				if peerID != "" {
					if knownPM, exists := knownPeerByID[peerID]; exists {
						enrichTriggerFromPeerMessage(trigger, knownPM)
						if msg.Steered {
							steeredPeerIDs[peerID] = true
						} else if !trigger.OverlapNotice {
							wokePeerIDs[peerID] = true
						}
						if msg.Seq > 0 && triggerSeqByPeerID[peerID] == 0 {
							triggerSeqByPeerID[peerID] = msg.Seq
						}
						if !msg.Timestamp.IsZero() && triggerTSByPeerID[peerID].IsZero() {
							triggerTSByPeerID[peerID] = msg.Timestamp
						}
					} else {
						synthPM := SynthesizePeerMessageFromTrigger(tl.SessionID, msg, trigger)
						synthKey := "peer-" + synthPM.ID
						if strings.TrimSpace(msg.ID) == "" && strings.TrimSpace(trigger.MessageID) == "" {
							synthKey = fmt.Sprintf("peer-%s-%d", synthPM.ID, idx)
						}
						syntheticPeerEntries = append(syntheticPeerEntries, indexedTimelineEntry{
							item: TimelineRenderItem{
								Key:             synthKey,
								Kind:            TimelineKindPeer,
								PeerMessage:     &synthPM,
								PeerDirection:   ResolvePeerDirection(tl.SessionID, synthPM),
								PeerWokeTurn:    !msg.Steered && !trigger.OverlapNotice,
								PeerSteeredTurn: msg.Steered,
							},
							seq: msg.Seq,
							ts:  msg.Timestamp,
						})
					}
				} else {
					synthPM := SynthesizePeerMessageFromTrigger(tl.SessionID, msg, trigger)
					synthKey := "peer-" + synthPM.ID
					if strings.TrimSpace(msg.ID) == "" {
						synthKey = fmt.Sprintf("peer-%s-%d", synthPM.ID, idx)
					}
					syntheticPeerEntries = append(syntheticPeerEntries, indexedTimelineEntry{
						item: TimelineRenderItem{
							Key:             synthKey,
							Kind:            TimelineKindPeer,
							PeerMessage:     &synthPM,
							PeerDirection:   ResolvePeerDirection(tl.SessionID, synthPM),
							PeerWokeTurn:    !msg.Steered && !trigger.OverlapNotice,
							PeerSteeredTurn: msg.Steered,
						},
						seq: msg.Seq,
						ts:  msg.Timestamp,
					})
				}

				if tid != "" {
					if !trigger.OverlapNotice || peerTriggerByTurn[tid] == nil {
						peerTriggerByTurn[tid] = clonePeerTurnTrigger(trigger)
					}
				}
				if !msg.Steered {
					pendingUserTurnID = msg.TurnID
					lastUserTurnID = msg.TurnID
					lastUserHarness = msg.Harness
					lastUserSeq = msg.Seq
					lastUserTS = msg.Timestamp
					lastUserIdx = len(normalEntries)
					keySeed := tid
					if keySeed == "" {
						keySeed = stableMsgKey
					}
					pendingPeerWake = &pendingPeerWakeState{
						turnID:  tid,
						keySeed: keySeed,
						harness: msg.Harness,
						trigger: clonePeerTurnTrigger(trigger),
					}
				}
				continue
			}

			if !msg.Steered {
				pendingUserTurnID = msg.TurnID
				lastUserTurnID = msg.TurnID
				lastUserHarness = msg.Harness
				lastUserSeq = msg.Seq
				lastUserTS = msg.Timestamp
				pendingPeerWake = nil
			}
			lastUserIdx = len(normalEntries)
			normalEntries = append(normalEntries, indexedTimelineEntry{
				item: TimelineRenderItem{
					Key:     fmt.Sprintf("u-%s-%d", stableMsgKey, msg.Seq),
					Kind:    TimelineKindUser,
					TurnID:  msg.TurnID,
					Harness: msg.Harness,
					Message: &msgCopy,
				},
				seq: msg.Seq,
				ts:  msg.Timestamp,
			})

		case protocol.RoleSystem:
			normalEntries = append(normalEntries, indexedTimelineEntry{
				item: TimelineRenderItem{
					Key:     fmt.Sprintf("sys-%s-%d", stableMsgKey, msg.Seq),
					Kind:    TimelineKindSystem,
					TurnID:  msg.TurnID,
					Message: &msgCopy,
				},
				seq: msg.Seq,
				ts:  msg.Timestamp,
			})

		default:
			turnID := msg.TurnID
			tid := strings.TrimSpace(turnID)
			if tid != "" {
				assistantTurnSeen[tid] = true
				lastActiveTurnID = tid
			}
			effEndSeq := msg.Seq
			if msg.LastSeq > effEndSeq {
				effEndSeq = msg.LastSeq
			}
			var cutoffSeq uint64
			var takeAll bool
			if msg.Streaming {
				if nextSteerSeqAfter[idx] > 0 {
					cutoffSeq = nextSteerSeqAfter[idx]
				} else if hasLaterAssistantInTurn[idx] && effEndSeq > 0 {
					cutoffSeq = effEndSeq
				} else {
					takeAll = true
				}
			} else {
				hasProse := strings.TrimSpace(msg.Content) != ""
				shouldSplit := effEndSeq > 0 && (nextSteerSeqAfter[idx] > 0 ||
					hasLaterAssistantInTurn[idx] ||
					hasProse)
				if shouldSplit {
					cutoffSeq = effEndSeq
				} else {
					takeAll = true
				}
			}

			var turnThoughts []ThoughtBlock
			if tid != "" {
				if b := thoughtsByTurn[tid]; b != nil {
					turnThoughts = slices.Clone(b.drain(cutoffSeq, takeAll))
				}
			}
			var turnTools []ToolCallState
			if tid != "" {
				if b := toolsByTurn[tid]; b != nil {
					turnTools = cloneToolCallSlice(b.drain(cutoffSeq, takeAll))
				}
			}
			var turnWorkLogs []protocol.WorkLogPayload
			if tid != "" {
				if b := workLogsByTurn[tid]; b != nil {
					turnWorkLogs = b.drain(cutoffSeq, takeAll)
				}
			}
			if tid != "" && turnID == pendingUserTurnID {
				pendingUserTurnID = ""
			}
			if pendingPeerWake != nil && (pendingPeerWake.turnID == "" || tid == "" || pendingPeerWake.turnID == tid) {
				pendingPeerWake = nil
			}
			activeTools, completedTools := splitToolCallsByActivity(turnTools)
			pinnedSubagents, regularWorkLogs, hasActiveWorkLog := splitWorkLogs(turnWorkLogs)
			resolvedHarness := resolveHarness(msg.Harness, harnessByTurn[tid], sessionHarness)
			streaming := msg.Streaming || hasUncompletedThought(turnThoughts) || len(activeTools) > 0 || hasActiveWorkLog

			block := TimelineRenderItem{
				Key:                    fmt.Sprintf("a-%s-%d", stableMsgKey, msg.Seq),
				Kind:                   TimelineKindAssistantTurn,
				TurnID:                 turnID,
				Harness:                resolvedHarness,
				Message:                &msgCopy,
				Thoughts:               turnThoughts,
				ToolCalls:              turnTools,
				ActiveToolCalls:        activeTools,
				CompletedToolCalls:     completedTools,
				PinnedSubagents:        pinnedSubagents,
				RegularWorkLogs:        regularWorkLogs,
				IsStreaming:            streaming,
				IsSyntheticPlaceholder: false,
				PeerTrigger:            clonePeerTurnTrigger(peerTriggerByTurn[tid]),
			}
			lastAssistantIdx = len(normalEntries)
			effSeq, effTS := effectiveMessageOrderAnchor(msg)
			normalEntries = append(normalEntries, indexedTimelineEntry{
				item: block,
				seq:  effSeq,
				ts:   effTS,
			})
		}
	}

	// Flush remaining unattached keyed thoughts/tools/worklogs into synthetic placeholder turns
	// (critical for Turn 2+ before the assistant's first message.delta arrives, as well as
	// post-steer and post-intermediate-message activity within an ongoing turn).
	seenUnattached := make(map[string]bool)
	flushRemainingTurn := func(turnID string) {
		if seenUnattached[turnID] {
			return
		}
		seenUnattached[turnID] = true
		settled := lastActiveTurnID != "" && turnID != lastActiveTurnID
		emitSyntheticAssistantForTurn(turnID, 0, true, settled)
	}
	for _, turnID := range thoughtTurnOrder {
		if b := thoughtsByTurn[turnID]; b != nil && b.hasRemaining() {
			flushRemainingTurn(turnID)
		}
	}
	for _, turnID := range toolTurnOrder {
		if b := toolsByTurn[turnID]; b != nil && b.hasRemaining() {
			flushRemainingTurn(turnID)
		}
	}
	for _, turnID := range workLogTurnOrder {
		if b := workLogsByTurn[turnID]; b != nil && b.hasRemaining() {
			flushRemainingTurn(turnID)
		}
	}

	// Unkeyed thoughts / tool calls project into their own synthetic placeholder turn.
	if len(unkeyedThoughts) > 0 || len(unkeyedTools) > 0 {
		keySeed := fmt.Sprintf("unkeyed-%d", len(normalEntries))
		if len(unkeyedThoughts) > 0 && strings.TrimSpace(unkeyedThoughts[0].ThoughtID) != "" {
			keySeed = "thought-" + strings.TrimSpace(unkeyedThoughts[0].ThoughtID)
		} else if len(unkeyedTools) > 0 && strings.TrimSpace(unkeyedTools[0].ToolCallID) != "" {
			keySeed = "tool-" + strings.TrimSpace(unkeyedTools[0].ToolCallID)
		}
		activeTools, completedTools := splitToolCallsByActivity(unkeyedTools)
		trimmedLastUserTurnID := strings.TrimSpace(lastUserTurnID)
		bindToLastUserTurn := trimmedLastUserTurnID != "" && !assistantTurnSeen[trimmedLastUserTurnID]
		boundTurnID := ""
		boundHarness := sessionHarness
		var boundTrigger *PeerTurnTrigger
		if bindToLastUserTurn {
			boundTurnID = lastUserTurnID
			boundHarness = resolveHarness(lastUserHarness, sessionHarness)
			boundTrigger = clonePeerTurnTrigger(peerTriggerByTurn[trimmedLastUserTurnID])
		}
		liveSessionFallback := isSessionRunning && ((bindToLastUserTurn && !isTurnCompleted(trimmedLastUserTurnID)) || trimmedLastUserTurnID == "")
		streaming := hasUncompletedThought(unkeyedThoughts) || len(activeTools) > 0 || liveSessionFallback
		seq := minPositiveSeq(firstThoughtSeq(unkeyedThoughts), firstToolSeq(unkeyedTools))
		ts := earliestNonZeroTime(firstThoughtTime(unkeyedThoughts), firstToolTime(unkeyedTools))

		block := TimelineRenderItem{
			Key:                    fmt.Sprintf("asst-pending-%s-%s", tl.SessionID, keySeed),
			Kind:                   TimelineKindAssistantTurn,
			TurnID:                 boundTurnID,
			Harness:                boundHarness,
			Thoughts:               slices.Clone(unkeyedThoughts),
			ToolCalls:              cloneToolCallSlice(unkeyedTools),
			ActiveToolCalls:        activeTools,
			CompletedToolCalls:     completedTools,
			IsStreaming:            streaming,
			IsSyntheticPlaceholder: true,
			PeerTrigger:            boundTrigger,
		}
		if bindToLastUserTurn || trimmedLastUserTurnID == "" {
			pendingPeerWake = nil
		}
		lastAssistantIdx = len(normalEntries)
		normalEntries = append(normalEntries, indexedTimelineEntry{item: block, seq: seq, ts: ts})
	}

	// Attach unkeyed WorkLog entries (splitting subagent entries into PinnedSubagents).
	// When a trailing user turn arrived after the previous assistant turn, synthesize a
	// new streaming placeholder so WorkLogs never attach back onto an earlier turn.
	if len(unkeyedWorkLogs) > 0 {
		pinnedSubagents, regularWorkLogs, hasActiveWorkLog := splitWorkLogs(unkeyedWorkLogs)
		if lastAssistantIdx < 0 || lastUserIdx > lastAssistantIdx {
			turnKey := strings.TrimSpace(lastUserTurnID)
			if turnKey == "" {
				turnKey = fmt.Sprintf("wl-%d", len(unkeyedWorkLogs))
			}
			synthBlock := TimelineRenderItem{
				Key:                    fmt.Sprintf("asst-worklog-%s-%s", tl.SessionID, turnKey),
				Kind:                   TimelineKindAssistantTurn,
				TurnID:                 lastUserTurnID,
				Harness:                resolveHarness(lastUserHarness, sessionHarness),
				PinnedSubagents:        pinnedSubagents,
				RegularWorkLogs:        regularWorkLogs,
				IsStreaming:            (isSessionRunning && !isTurnCompleted(strings.TrimSpace(lastUserTurnID))) || hasActiveWorkLog,
				IsSyntheticPlaceholder: true,
				PeerTrigger:            clonePeerTurnTrigger(peerTriggerByTurn[strings.TrimSpace(lastUserTurnID)]),
			}
			pendingPeerWake = nil
			lastAssistantIdx = len(normalEntries)
			normalEntries = append(normalEntries, indexedTimelineEntry{item: synthBlock, seq: lastUserSeq, ts: lastUserTS})
		} else {
			existing := &normalEntries[lastAssistantIdx].item
			existing.PinnedSubagents = append(existing.PinnedSubagents, pinnedSubagents...)
			existing.RegularWorkLogs = append(existing.RegularWorkLogs, regularWorkLogs...)
			if hasActiveWorkLog {
				existing.IsStreaming = true
			}
		}
	}

	// Attach inline diff summary counters to the latest assistant turn block.
	if lastAssistantIdx >= 0 && diff != nil && len(diff.Files) > 0 {
		addTotal, delTotal := summarizeDiffTotals(*diff)
		existing := &normalEntries[lastAssistantIdx].item
		existing.ShowDiffSummary = true
		existing.DiffFilesCount = len(diff.Files)
		existing.DiffAdditions = addTotal
		existing.DiffDeletions = delTotal
	}

	// Attach per-turn token throughput, total token metrics, and non-normal StopReason
	// to the final assistant render item of each turn so multi-segment turns do not
	// duplicate badges while aggregating fallback text across all segments of the turn.
	lastAssistantByTurn := make(map[string]int)
	turnAssistantTexts := make(map[string][]string)
	turnAssistantThoughts := make(map[string][]ThoughtBlock)
	for i := range normalEntries {
		item := &normalEntries[i].item
		if item.Kind != TimelineKindAssistantTurn {
			continue
		}
		if tid := strings.TrimSpace(item.TurnID); tid != "" {
			lastAssistantByTurn[tid] = i
			if item.Message != nil && item.Message.Content != "" {
				turnAssistantTexts[tid] = append(turnAssistantTexts[tid], item.Message.Content)
			}
			if len(item.Thoughts) > 0 {
				turnAssistantThoughts[tid] = append(turnAssistantThoughts[tid], item.Thoughts...)
			}
		}
	}
	for i := range normalEntries {
		item := &normalEntries[i].item
		if item.Kind != TimelineKindAssistantTurn {
			continue
		}
		tid := strings.TrimSpace(item.TurnID)
		if tid != "" && lastAssistantByTurn[tid] != i {
			continue
		}
		var summary *TurnSummary
		if tid != "" && len(tl.Turns) > 0 {
			if s, ok := tl.Turns[tid]; ok {
				sCopy := s
				summary = &sCopy
			}
		}
		fallbackMsg := item.Message
		fallbackThoughts := item.Thoughts
		if tid != "" {
			if texts := turnAssistantTexts[tid]; len(texts) > 1 || (fallbackMsg == nil && len(texts) > 0) {
				fallbackMsg = &TimelineMessage{Content: strings.Join(texts, "\n")}
			}
			if allTh := turnAssistantThoughts[tid]; len(allTh) > len(fallbackThoughts) {
				fallbackThoughts = allTh
			}
		}
		item.TurnMetrics = ComputeTurnMetrics(item.Harness, summary, fallbackMsg, fallbackThoughts, item.IsStreaming)

		var rawStopReason string
		if summary != nil && strings.TrimSpace(summary.StopReason) != "" {
			rawStopReason = summary.StopReason
		} else if item.Message != nil && strings.TrimSpace(item.Message.StopReason) != "" {
			rawStopReason = item.Message.StopReason
		}
		if sr := normalizeNonNormalStopReason(rawStopReason); sr != "" {
			item.StopReason = sr
			if item.Message != nil && item.Message.StopReason == "" {
				item.Message.StopReason = sr
			}
		}
	}

	// Interleave PeerMessage entries chronologically / by delivered_seq via two-pointer merge.
	orderedPeers := orderPeerMessagesForPresenter(tl.PeerMessages)
	peersByID := make(map[string]protocol.PeerMessage, len(orderedPeers)+len(syntheticPeerEntries))
	for _, pm := range orderedPeers {
		if id := strings.TrimSpace(pm.ID); id != "" {
			if _, exists := peersByID[id]; !exists {
				peersByID[id] = pm
			}
		}
	}
	for _, entry := range syntheticPeerEntries {
		if entry.item.PeerMessage != nil {
			if id := strings.TrimSpace(entry.item.PeerMessage.ID); id != "" {
				if _, exists := peersByID[id]; !exists {
					peersByID[id] = *entry.item.PeerMessage
				}
			}
		}
	}

	ephemeralSubagentChildIDs := EphemeralSubagentCardChildIDs(tl.WorkLog)
	peerEntries := make([]indexedTimelineEntry, 0, len(orderedPeers))
	for idx, pm := range orderedPeers {
		if IsSubsumedEphemeralSpawnPeerMessage(tl.SessionID, pm, ephemeralSubagentChildIDs) {
			continue
		}
		pmCopy := clonePeerMessage(pm)
		rawPeerID := strings.TrimSpace(pm.ID)
		peerKeyID := rawPeerID
		if peerKeyID == "" {
			peerKeyID = fmt.Sprintf("%s-%d-%d", tl.SessionID, pm.DeliveredSeq, idx)
		}
		isWoke := rawPeerID != "" && wokePeerIDs[rawPeerID]
		isSteered := rawPeerID != "" && steeredPeerIDs[rawPeerID]
		item := TimelineRenderItem{
			Key:             "peer-" + peerKeyID,
			Kind:            TimelineKindPeer,
			PeerMessage:     &pmCopy,
			PeerDirection:   ResolvePeerDirection(tl.SessionID, pmCopy),
			PeerWokeTurn:    isWoke,
			PeerSteeredTurn: isSteered,
		}
		if replyCtx, ok := ResolvePeerReplyContextWithIndex(pmCopy, peersByID, nil, nil); ok {
			item.PeerReplySender = replyCtx.SenderTag
			item.PeerReplyPreview = replyCtx.Preview
		}
		var trigSeq uint64
		var trigTS time.Time
		if rawPeerID != "" {
			trigSeq = triggerSeqByPeerID[rawPeerID]
			trigTS = triggerTSByPeerID[rawPeerID]
		}
		entrySeq := pm.DeliveredSeq
		if (isWoke || isSteered) && trigSeq > 0 {
			entrySeq = trigSeq
		} else if entrySeq == 0 {
			entrySeq = trigSeq
		}
		entryTS := pm.CreatedAt
		if (isWoke || isSteered) && !trigTS.IsZero() {
			entryTS = trigTS
		} else if entryTS.IsZero() {
			entryTS = trigTS
		}
		peerEntries = append(peerEntries, indexedTimelineEntry{
			item: item,
			seq:  entrySeq,
			ts:   entryTS,
		})
	}
	for i := range syntheticPeerEntries {
		if syntheticPeerEntries[i].item.PeerMessage != nil {
			if replyCtx, ok := ResolvePeerReplyContextWithIndex(*syntheticPeerEntries[i].item.PeerMessage, peersByID, nil, nil); ok {
				syntheticPeerEntries[i].item.PeerReplySender = replyCtx.SenderTag
				syntheticPeerEntries[i].item.PeerReplyPreview = replyCtx.Preview
			}
		}
	}
	orderIndexedTimelineEntries(peerEntries)
	orderIndexedTimelineEntries(syntheticPeerEntries)
	peerEntries = mergeOrderedTimelineEntries(peerEntries, syntheticPeerEntries)

	merged := make([]TimelineRenderItem, 0, len(normalEntries)+len(peerEntries)+len(tl.Optimistic)+1)
	ni, pi := 0, 0
	for ni < len(normalEntries) && pi < len(peerEntries) {
		p := peerEntries[pi]
		n := normalEntries[ni]
		if peerEntryBeforeNormalEntry(p, n) {
			merged = append(merged, p.item)
			pi++
		} else {
			merged = append(merged, n.item)
			ni++
		}
	}
	for ; ni < len(normalEntries); ni++ {
		merged = append(merged, normalEntries[ni].item)
	}
	for ; pi < len(peerEntries); pi++ {
		merged = append(merged, peerEntries[pi].item)
	}

	// Append unconfirmed optimistic bubbles and trailing structured session error.
	for idx, opt := range tl.Optimistic {
		optCopy := opt
		optCopy.Attachments = slices.Clone(opt.Attachments)
		optCopy.Annotations = slices.Clone(opt.Annotations)
		optKey := strings.TrimSpace(opt.ClientMsgID)
		if optKey == "" {
			optKey = fmt.Sprintf("%d", idx)
		}
		merged = append(merged, TimelineRenderItem{
			Key:        "opt-" + optKey,
			Kind:       TimelineKindOptimistic,
			Optimistic: &optCopy,
		})
	}
	// When the remote host has confirmed a user or peer-woken turn (no pending optimistic
	// bubble at tail) and the session is running before any thought/tool/reply chunk arrives,
	// project an immediate synthetic streaming thinking placeholder matching desktop pool_bridge.go.
	if isSessionRunning && tl.LastError == nil && len(tl.Optimistic) == 0 && len(merged) > 0 {
		last := merged[len(merged)-1]
		if last.Kind == TimelineKindPeer && !last.PeerWokeTurn && !last.PeerSteeredTurn {
			// Walk back past any trailing unrelated (ambient/broadcast) peer messages so they
			// do not suppress the running turn's synthetic thinking placeholder.
			for i := len(merged) - 2; i >= 0; i-- {
				if merged[i].Kind == TimelineKindPeer && !merged[i].PeerWokeTurn && !merged[i].PeerSteeredTurn {
					continue
				}
				last = merged[i]
				break
			}
		}
		if last.Kind == TimelineKindUser && last.Message != nil && !last.Message.Steered {
			turnID := strings.TrimSpace(last.Message.TurnID)
			if turnID == "" || !isTurnCompleted(turnID) {
				keySeed := turnID
				if keySeed == "" {
					keySeed = last.Key
				}
				candKey := fmt.Sprintf("asst-pending-%s-%s", tl.SessionID, keySeed)
				if !hasTimelineRenderKey(merged, candKey) {
					merged = append(merged, TimelineRenderItem{
						Key:                    candKey,
						Kind:                   TimelineKindAssistantTurn,
						TurnID:                 turnID,
						Harness:                resolveHarness(last.Message.Harness, sessionHarness),
						IsStreaming:            true,
						IsSyntheticPlaceholder: true,
					})
				}
			}
		} else if last.Kind == TimelineKindUser && last.Message != nil && last.Message.Steered {
			turnID := strings.TrimSpace(last.Message.TurnID)
			if (turnID == "" || !isTurnCompleted(turnID)) && !hasStreamingAssistantForTurn(merged, turnID) {
				keySeed := turnID
				if keySeed == "" {
					keySeed = last.Key
				}
				candKey := fmt.Sprintf("asst-pending-%s-%s-steer-%d", tl.SessionID, keySeed, last.Message.Seq)
				if !hasTimelineRenderKey(merged, candKey) {
					resolvedHarness := resolveHarness(last.Message.Harness, harnessByTurn[turnID], sessionHarness)
					var turnMetrics *TurnMetrics
					if turnID != "" && len(tl.Turns) > 0 {
						if s, ok := tl.Turns[turnID]; ok {
							sCopy := s
							turnMetrics = ComputeTurnMetrics(resolvedHarness, &sCopy, nil, nil, true)
						}
					}
					clearLiveTurnMetricsForTurn(merged, turnID)
					merged = append(merged, TimelineRenderItem{
						Key:                    candKey,
						Kind:                   TimelineKindAssistantTurn,
						TurnID:                 turnID,
						Harness:                resolvedHarness,
						IsStreaming:            true,
						IsSyntheticPlaceholder: true,
						TurnMetrics:            turnMetrics,
					})
				}
			}
		} else if last.Kind == TimelineKindPeer && last.PeerSteeredTurn && lastActiveTurnID != "" &&
			!isTurnCompleted(lastActiveTurnID) && !hasStreamingAssistantForTurn(merged, lastActiveTurnID) {
			candKey := fmt.Sprintf("asst-pending-%s-%s-peersteer-%s", tl.SessionID, lastActiveTurnID, last.Key)
			if !hasTimelineRenderKey(merged, candKey) {
				resolvedHarness := resolveHarness(harnessByTurn[lastActiveTurnID], sessionHarness)
				var turnMetrics *TurnMetrics
				if len(tl.Turns) > 0 {
					if s, ok := tl.Turns[lastActiveTurnID]; ok {
						sCopy := s
						turnMetrics = ComputeTurnMetrics(resolvedHarness, &sCopy, nil, nil, true)
					}
				}
				clearLiveTurnMetricsForTurn(merged, lastActiveTurnID)
				merged = append(merged, TimelineRenderItem{
					Key:                    candKey,
					Kind:                   TimelineKindAssistantTurn,
					TurnID:                 lastActiveTurnID,
					Harness:                resolvedHarness,
					IsStreaming:            true,
					IsSyntheticPlaceholder: true,
					TurnMetrics:            turnMetrics,
				})
			}
		} else if pendingPeerWake != nil && (pendingPeerWake.turnID == "" || !isTurnCompleted(pendingPeerWake.turnID)) {
			candKey := fmt.Sprintf("asst-pending-%s-%s", tl.SessionID, pendingPeerWake.keySeed)
			if !hasTimelineRenderKey(merged, candKey) {
				merged = append(merged, TimelineRenderItem{
					Key:                    candKey,
					Kind:                   TimelineKindAssistantTurn,
					TurnID:                 pendingPeerWake.turnID,
					Harness:                resolveHarness(pendingPeerWake.harness, sessionHarness),
					IsStreaming:            true,
					IsSyntheticPlaceholder: true,
					PeerTrigger:            clonePeerTurnTrigger(pendingPeerWake.trigger),
				})
			}
		}
	}
	if tl.LastError != nil {
		errCopy := cloneSessionError(tl.LastError)
		merged = append(merged, TimelineRenderItem{
			Key:          "session-error-" + tl.SessionID,
			Kind:         TimelineKindSessionError,
			SessionError: errCopy,
		})
	}

	ensureUniqueTimelineKeys(merged)
	return merged
}

// IsDegenerateToolFillerText reports whether s is empty/whitespace-only or a
// standalone placeholder dot/ellipsis token (".", "..", "...", "…", "。", "·", "•")
// commonly emitted by reasoning models / compatibility gateways before tool calls.
func IsDegenerateToolFillerText(s string) bool {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return true
	}
	count := 0
	for _, r := range trimmed {
		switch r {
		case '.', '。', '…', '·', '•':
			count++
			if count > 3 {
				return false
			}
		default:
			return false
		}
	}
	return count > 0
}

// IsTransparentFillerAssistantMessage reports whether an assistant message is a
// degenerate tool-step placeholder (pure whitespace or standalone dot/ellipsis)
// that should be collapsed out of timeline rendering so its thoughts and tool
// calls fold cleanly into unified activity cards rather than spawning repeated
// "." cards with export buttons.
func IsTransparentFillerAssistantMessage(
	msg TimelineMessage,
	turnHasToolOrWorkLog bool,
	turnHasThought bool,
	turnHasNonFillerAssistant bool,
	turnHasSteer bool,
	isTurnRunning bool,
) bool {
	if msg.Role != protocol.RoleAssistant {
		return false
	}
	if len(msg.Attachments) > 0 || len(msg.Annotations) > 0 {
		return false
	}
	trimmed := strings.TrimSpace(msg.Content)
	if trimmed == "" {
		return turnHasToolOrWorkLog || turnHasThought || turnHasNonFillerAssistant || turnHasSteer || isTurnRunning
	}
	if !IsDegenerateToolFillerText(trimmed) {
		return false
	}
	return turnHasToolOrWorkLog || turnHasNonFillerAssistant || isTurnRunning
}

type turnSeqBucket[T any] struct {
	items    []T
	consumed []bool
	start    int
	seqOf    func(T) uint64
}

func (b *turnSeqBucket[T]) hasRemaining() bool {
	if b == nil {
		return false
	}
	return b.start < len(b.items)
}

func (b *turnSeqBucket[T]) drain(maxSeq uint64, takeAll bool) []T {
	if b == nil || b.start >= len(b.items) {
		return nil
	}
	if len(b.consumed) < len(b.items) {
		grown := make([]bool, len(b.items))
		copy(grown, b.consumed)
		b.consumed = grown
	}
	var out []T
	if takeAll || maxSeq == 0 {
		for i := b.start; i < len(b.items); i++ {
			if b.consumed[i] {
				continue
			}
			b.consumed[i] = true
			out = append(out, b.items[i])
		}
		b.start = len(b.items)
		return out
	}
	for i := b.start; i < len(b.items); i++ {
		if b.consumed[i] {
			continue
		}
		seq := b.seqOf(b.items[i])
		if seq == 0 || seq <= maxSeq {
			b.consumed[i] = true
			out = append(out, b.items[i])
		}
	}
	for b.start < len(b.items) && b.consumed[b.start] {
		b.start++
	}
	return out
}

func (b *turnSeqBucket[T]) hasRemainingAfter(cutoffSeq uint64, pred func(T) bool) bool {
	if b == nil || b.start >= len(b.items) {
		return false
	}
	for i := b.start; i < len(b.items); i++ {
		if i < len(b.consumed) && b.consumed[i] {
			continue
		}
		if b.seqOf(b.items[i]) > cutoffSeq && pred(b.items[i]) {
			return true
		}
	}
	return false
}

func hasStreamingAssistantForTurn(items []TimelineRenderItem, turnID string) bool {
	tid := strings.TrimSpace(turnID)
	for i := range items {
		if items[i].Kind != TimelineKindAssistantTurn || !items[i].IsStreaming {
			continue
		}
		if tid == "" || strings.TrimSpace(items[i].TurnID) == tid {
			return true
		}
	}
	return false
}

func clearLiveTurnMetricsForTurn(items []TimelineRenderItem, turnID string) {
	tid := strings.TrimSpace(turnID)
	if tid == "" {
		return
	}
	for i := range items {
		if items[i].Kind == TimelineKindAssistantTurn &&
			strings.TrimSpace(items[i].TurnID) == tid &&
			items[i].TurnMetrics != nil &&
			items[i].TurnMetrics.IsLive {
			items[i].TurnMetrics = nil
		}
	}
}

func hasTimelineRenderKey(items []TimelineRenderItem, key string) bool {
	for i := range items {
		if items[i].Key == key {
			return true
		}
	}
	return false
}

func ensureUniqueTimelineKeys(items []TimelineRenderItem) {
	if len(items) == 0 {
		return
	}
	seen := make(map[string]int, len(items))
	for i := range items {
		base := strings.TrimSpace(items[i].Key)
		if base == "" {
			base = fmt.Sprintf("item-%d", i)
		}
		if count := seen[base]; count == 0 {
			items[i].Key = base
			seen[base] = 1
		} else {
			next := count
			var candidate string
			for {
				candidate = fmt.Sprintf("%s#dup%d", base, next)
				next++
				if seen[candidate] == 0 {
					break
				}
			}
			seen[base] = next
			seen[candidate] = 1
			items[i].Key = candidate
		}
	}
}

// BuildAttentionBuckets classifies all active (non-archived) sessions in snap into
// prioritized triage buckets: NeedsYou (approvals & errors), Working (running),
// Ready (top 12 remaining), and Settled (remaining beyond 12).
func BuildAttentionBuckets(snap StateSnapshot) AttentionBuckets {
	buckets := AttentionBuckets{
		NeedsYou: []AttentionEntry{},
		Working:  []AttentionEntry{},
		Ready:    []AttentionEntry{},
		Settled:  []AttentionEntry{},
	}
	if len(snap.Sessions) == 0 {
		return buckets
	}

	projectMap := indexProjectsByID(snap.Projects)
	worktreeMap := indexWorktreesByID(snap.Worktrees)
	hostNames := indexHostNamesByID(snap.Hosts)

	sessions := make([]protocol.Session, 0, len(snap.Sessions))
	for _, sess := range snap.Sessions {
		if strings.TrimSpace(sess.ID) == "" {
			continue
		}
		sessions = append(sessions, sess)
	}
	sortSessionsByUpdatedDesc(sessions)

	activeSubsByParent := BuildActiveSubagentsByParent(snap)

	type sortableAttentionRow struct {
		entry      AttentionEntry
		pinned     bool
		isApproval bool
		sortTS     time.Time
	}

	var (
		needsYouRows []sortableAttentionRow
		workingRows  []sortableAttentionRow
		otherEntries []AttentionEntry
	)

	for _, sess := range sessions {
		approvals := sortedSessionApprovals(snap.Approvals[sess.ID])
		childSubagents := activeSubsByParent[sess.ID]
		subRollup := RollupParentActiveSubagents(activeSubsByParent, sess.ID)
		unreadApprovals := max(sess.UnreadApprovals, len(approvals))
		if subRollup.WaitingApproval {
			unreadApprovals += subRollup.ApprovalCount
		}
		needsApproval := sess.Status == protocol.SessionWaitingApproval || unreadApprovals > 0 || subRollup.WaitingApproval
		if sess.Ephemeral && !needsApproval {
			continue
		}
		isError := sess.Status == protocol.SessionError
		pinned := sess.Pinned && !sess.Archived

		var lastCompletedPtr *time.Time
		if sess.LastCompletedAt != nil && !sess.LastCompletedAt.IsZero() {
			t := sess.LastCompletedAt.UTC()
			lastCompletedPtr = &t
		}

		additions, deletions := resolveSessionDiffCounts(snap, sess)
		entry := AttentionEntry{
			SessionID:       sess.ID,
			HostID:          sess.HostID,
			ProjectID:       sess.ProjectID,
			ProjectName:     resolveSessionProjectName(sess, projectMap, hostNames),
			Title:           sess.Title,
			Harness:         EffectiveLastTurnHarness(sess),
			Status:          sess.Status,
			SourceBranch:    resolveSessionSourceBranch(snap, sess, projectMap, worktreeMap),
			UnreadApprovals: unreadApprovals,
			OverlapCount:    len(snap.OverlapsForSession(sess.ID)),
			Additions:       additions,
			Deletions:       deletions,
			UpdatedAt:       sess.UpdatedAt,
			LastCompletedAt: lastCompletedPtr,
			Unread:          sess.Unread,
			Muted:           sess.Muted,
		}

		switch {
		case needsApproval:
			entry.ReasonKind = AttentionReasonApproval
			if len(approvals) > 0 {
				top := approvals[0]
				wsRoot := resolveSessionWorkspaceRoot(sess, projectMap, worktreeMap)
				entry.RiskBoundary = string(protocol.ClassifyApprovalBoundary(top, wsRoot))
				entry.ReasonSummary = summarizeApprovalRequest(top)
			} else if subRollup.WaitingApproval {
				for _, sub := range childSubagents {
					if !sub.WaitingApproval {
						continue
					}
					if childApprs := sortedSessionApprovals(snap.Approvals[sub.ChildSessionID]); len(childApprs) > 0 {
						top := childApprs[0]
						wsRoot := resolveSessionWorkspaceRoot(sess, projectMap, worktreeMap)
						if childSess, ok := snap.Sessions[sub.ChildSessionID]; ok {
							wsRoot = resolveSessionWorkspaceRoot(childSess, projectMap, worktreeMap)
						}
						entry.RiskBoundary = string(protocol.ClassifyApprovalBoundary(top, wsRoot))
						entry.ReasonSummary = summarizeApprovalRequest(top)
					} else if strings.TrimSpace(sub.Title) != "" {
						entry.ReasonSummary = strings.TrimSpace(sub.Title)
					}
					break
				}
			}
			waitTS := EffectiveSessionWaitingSince(sess, approvals, childSubagents)
			if !waitTS.IsZero() {
				t := waitTS
				entry.WaitingSince = &t
			}
			needsYouRows = append(needsYouRows, sortableAttentionRow{
				entry:      entry,
				pinned:     pinned,
				isApproval: true,
				sortTS:     waitTS,
			})

		case isError:
			entry.ReasonKind = AttentionReasonError
			if tl := snap.Timelines[sess.ID]; tl != nil && tl.LastError != nil {
				entry.ReasonSummary = summarizeSessionError(tl.LastError)
			}
			waitTS := EffectiveSessionWaitingSince(sess, approvals, childSubagents)
			if !waitTS.IsZero() {
				t := waitTS
				entry.WaitingSince = &t
			}
			needsYouRows = append(needsYouRows, sortableAttentionRow{
				entry:      entry,
				pinned:     pinned,
				isApproval: false,
				sortTS:     waitTS,
			})

		case IsSessionEffectivelyRunning(sess, snap.Timelines[sess.ID]) || subRollup.Count > 0:
			workTS := EffectiveSessionWorkingSince(sess, snap.Timelines[sess.ID], childSubagents)
			if !workTS.IsZero() {
				t := workTS
				entry.WorkingSince = &t
			}
			workingRows = append(workingRows, sortableAttentionRow{
				entry:  entry,
				pinned: pinned,
				sortTS: workTS,
			})

		default:
			otherEntries = append(otherEntries, entry)
		}
	}

	sort.Slice(needsYouRows, func(i, j int) bool {
		a, b := needsYouRows[i], needsYouRows[j]
		if a.pinned != b.pinned {
			return a.pinned
		}
		if a.isApproval != b.isApproval {
			return a.isApproval
		}
		if cmp := compareTimeAscZeroLast(a.sortTS, b.sortTS); cmp != 0 {
			return cmp < 0
		}
		return a.entry.SessionID < b.entry.SessionID
	})
	sort.Slice(workingRows, func(i, j int) bool {
		a, b := workingRows[i], workingRows[j]
		if a.pinned != b.pinned {
			return a.pinned
		}
		if cmp := compareTimeAscZeroLast(a.sortTS, b.sortTS); cmp != 0 {
			return cmp < 0
		}
		return a.entry.SessionID < b.entry.SessionID
	})

	buckets.NeedsYou = make([]AttentionEntry, len(needsYouRows))
	for i, row := range needsYouRows {
		buckets.NeedsYou[i] = row.entry
	}
	if len(workingRows) > 0 {
		buckets.Working = make([]AttentionEntry, len(workingRows))
		for i, row := range workingRows {
			buckets.Working[i] = row.entry
		}
	}
	if len(otherEntries) <= DefaultAttentionReadyLimit {
		if len(otherEntries) > 0 {
			buckets.Ready = otherEntries
		}
	} else {
		buckets.Ready = append([]AttentionEntry(nil), otherEntries[:DefaultAttentionReadyLimit]...)
		buckets.Settled = append([]AttentionEntry(nil), otherEntries[DefaultAttentionReadyLimit:]...)
	}

	return buckets
}

// ValidateLinearMerge checks linear merge policy guardrails for strategy and commitMessage
// and synthesizes a conventional default commit title (`feat(<scope>): <summary>`).
func ValidateLinearMerge(strategy, commitMessage, projectName, sessionTitle string) MergeValidationResult {
	defaultTitle := buildDefaultSquashCommitTitle(projectName, sessionTitle)
	if !strings.EqualFold(strings.TrimSpace(strategy), MergeStrategySquash) {
		return MergeValidationResult{
			Valid:        true,
			ErrorCode:    MergeErrNone,
			DefaultTitle: defaultTitle,
		}
	}

	trimmed := strings.TrimSpace(commitMessage)
	if trimmed == "" {
		return MergeValidationResult{
			Valid:        false,
			ErrorCode:    MergeErrEmpty,
			DefaultTitle: defaultTitle,
		}
	}
	if strings.HasPrefix(strings.ToLower(trimmed), "merge branch") {
		return MergeValidationResult{
			Valid:        false,
			ErrorCode:    MergeErrBareMergeTitle,
			DefaultTitle: defaultTitle,
		}
	}
	return MergeValidationResult{
		Valid:        true,
		ErrorCode:    MergeErrNone,
		DefaultTitle: defaultTitle,
	}
}

// RankWorktreeFiles ranks file candidates for @-mention and quick-picker autocomplete.
// Modified files always float to the top, followed by match tier:
// exact basename (100) > basename prefix (80) > basename contains (60) >
// path contains (40) > subsequence (20) (or 10 when query is empty), then path ascending.
func RankWorktreeFiles(files []string, modified []string, query string, limit int) []RankedFileCandidate {
	if limit <= 0 {
		limit = DefaultRankedFilesLimit
	}

	modExact := make(map[string]bool, len(modified)*2)
	seenNorm := make(map[string]bool, len(files)+len(modified))
	candidates := make([]string, 0, len(files)+len(modified))

	addPath := func(raw string, isMod bool) {
		p := strings.TrimSpace(raw)
		if p == "" {
			return
		}
		norm := normalizeSlashPath(p)
		if isMod {
			modExact[p] = true
			modExact[norm] = true
		}
		if !seenNorm[norm] {
			seenNorm[norm] = true
			candidates = append(candidates, p)
		}
	}

	for _, p := range modified {
		addPath(p, true)
	}
	for _, p := range files {
		addPath(p, false)
	}

	queryLower := normalizeSlashPath(strings.ToLower(strings.TrimSpace(query)))
	ranked := make([]RankedFileCandidate, 0, len(candidates))
	for _, p := range candidates {
		norm := normalizeSlashPath(p)
		score, ok := scoreWorktreeFileMatch(norm, queryLower)
		if !ok {
			continue
		}
		ranked = append(ranked, RankedFileCandidate{
			Path:     p,
			Modified: modExact[p] || modExact[norm],
			Score:    score,
		})
	}

	sort.Slice(ranked, func(i, j int) bool {
		if ranked[i].Modified != ranked[j].Modified {
			return ranked[i].Modified
		}
		if ranked[i].Score != ranked[j].Score {
			return ranked[i].Score > ranked[j].Score
		}
		return ranked[i].Path < ranked[j].Path
	})

	if len(ranked) > limit {
		ranked = ranked[:limit]
	}
	return ranked
}

// RankProjectSessions ranks sibling sessions within a project for @session mention autocomplete.
// It filters to the same project (when projectID is non-empty), excludes currentSessionID,
// merges live PeerPresence and WorktreeInfo metadata, scores matches deterministically across
// title/branch/session_id/harness/intent/active_tool/subsequence, and sorts by score (when query
// is non-empty), active status priority, recency, title, and session ID.
func RankProjectSessions(
	sessions []protocol.Session,
	presences map[string]protocol.PeerPresence,
	worktrees map[string]protocol.WorktreeInfo,
	currentSessionID string,
	projectID string,
	query string,
	limit int,
) []RankedSessionCandidate {
	return RankProjectSessionsForWorkspace(sessions, presences, worktrees, currentSessionID, projectID, query, limit, true)
}

// RankProjectSessionsForWorkspace ranks sibling sessions within a project for @session
// mention autocomplete. When isGit is false (plain folder workspace), Git branch and
// worktree-name fallback metadata are suppressed and excluded from query matching.
func RankProjectSessionsForWorkspace(
	sessions []protocol.Session,
	presences map[string]protocol.PeerPresence,
	worktrees map[string]protocol.WorktreeInfo,
	currentSessionID string,
	projectID string,
	query string,
	limit int,
	isGit bool,
) []RankedSessionCandidate {
	if limit <= 0 {
		limit = DefaultRankedSessionsLimit
	}
	currentSessionID = strings.TrimSpace(currentSessionID)
	projectID = strings.TrimSpace(projectID)
	queryLower := strings.ToLower(strings.TrimSpace(query))

	type rankedSessionRow struct {
		candidate  RankedSessionCandidate
		priority   int
		updatedAt  time.Time
		titleLower string
	}

	seen := make(map[string]bool, len(sessions))
	rows := make([]rankedSessionRow, 0, len(sessions))

	for _, sess := range sessions {
		id := strings.TrimSpace(sess.ID)
		if id == "" || seen[id] {
			continue
		}
		if sess.Ephemeral {
			continue
		}
		if currentSessionID != "" && id == currentSessionID {
			continue
		}
		sessProjectID := strings.TrimSpace(sess.ProjectID)
		if projectID != "" && sessProjectID != projectID {
			continue
		}
		seen[id] = true

		var pres protocol.PeerPresence
		if presences != nil {
			pres = presences[id]
		}
		var wt protocol.WorktreeInfo
		if worktrees != nil {
			if wtID := strings.TrimSpace(sess.WorktreeID); wtID != "" {
				wt = worktrees[wtID]
			}
		}

		status := pres.Status
		if strings.TrimSpace(string(status)) == "" {
			status = sess.Status
		}
		if strings.TrimSpace(string(status)) == "" {
			status = protocol.SessionIdle
		}

		branch := ""
		if isGit {
			branch = strings.TrimSpace(pres.Branch)
			if branch == "" {
				branch = strings.TrimSpace(wt.Branch)
			}
			if branch == "" {
				branch = strings.TrimSpace(wt.Name)
			}
			if branch == "" && sess.SourceContext != nil {
				branch = strings.TrimSpace(sess.SourceContext.Branch)
			}
		}

		title := strings.TrimSpace(sess.Title)
		if title == "" {
			title = strings.TrimSpace(pres.Title)
		}
		if title == "" {
			title = id
		}

		harness := resolveHarness(sess.Harness, pres.Harness)
		activeTool := strings.TrimSpace(pres.ActiveTool)
		currentIntent := strings.TrimSpace(pres.CurrentIntent)
		touchedCount := len(pres.TouchedFiles)

		score, ok := scoreProjectSessionMatch(title, branch, id, harness, currentIntent, activeTool, queryLower)
		if !ok {
			continue
		}

		updatedAt := sess.UpdatedAt
		if pres.UpdatedAt.After(updatedAt) {
			updatedAt = pres.UpdatedAt
		}

		rows = append(rows, rankedSessionRow{
			candidate: RankedSessionCandidate{
				SessionID:    id,
				ProjectID:    sessProjectID,
				Title:        title,
				Harness:      harness,
				Status:       status,
				Branch:       branch,
				ActiveTool:   activeTool,
				TouchedCount: touchedCount,
				Score:        score,
			},
			priority:   sessionMentionPriority(status),
			updatedAt:  updatedAt,
			titleLower: strings.ToLower(title),
		})
	}

	sort.Slice(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if queryLower != "" && a.candidate.Score != b.candidate.Score {
			return a.candidate.Score > b.candidate.Score
		}
		if a.priority != b.priority {
			return a.priority > b.priority
		}
		if !a.updatedAt.Equal(b.updatedAt) {
			return a.updatedAt.After(b.updatedAt)
		}
		if a.titleLower != b.titleLower {
			return a.titleLower < b.titleLower
		}
		return a.candidate.SessionID < b.candidate.SessionID
	})

	if len(rows) > limit {
		rows = rows[:limit]
	}
	out := make([]RankedSessionCandidate, len(rows))
	for i, r := range rows {
		out[i] = r.candidate
	}
	return out
}

// WindowPlanSteps enforces the compact Plan Tray windowing invariant: when len(steps)
// exceeds maxUnwindowed (default 6), returns a slice of windowSize (default 3) steps
// centered around the current `in_progress` step or the first `pending` step.
func WindowPlanSteps(steps []protocol.PlanStep, maxUnwindowed, windowSize int) []protocol.PlanStep {
	if len(steps) == 0 {
		return []protocol.PlanStep{}
	}
	if maxUnwindowed <= 0 {
		maxUnwindowed = DefaultPlanMaxUnwindowed
	}
	if windowSize <= 0 {
		windowSize = DefaultPlanWindowSize
	}
	if len(steps) <= maxUnwindowed {
		return slices.Clone(steps)
	}

	activeIdx := -1
	for i, s := range steps {
		if strings.EqualFold(strings.TrimSpace(s.Status), "in_progress") {
			activeIdx = i
			break
		}
	}
	if activeIdx < 0 {
		for i, s := range steps {
			if strings.EqualFold(strings.TrimSpace(s.Status), "pending") {
				activeIdx = i
				break
			}
		}
	}
	if activeIdx < 0 {
		activeIdx = len(steps) - 1
	}

	clampedWindow := min(max(windowSize, 1), len(steps))
	start := activeIdx - clampedWindow/2
	if start < 0 {
		start = 0
	}
	if maxStart := len(steps) - clampedWindow; start > maxStart {
		start = maxStart
	}
	return slices.Clone(steps[start : start+clampedWindow])
}

func finalizeLiveActivitySnapshot(out LiveActivitySnapshot) LiveActivitySnapshot {
	const maxChars = 120
	out.TopApprovalSummary = truncateLiveActivityText(out.TopApprovalSummary, maxChars)
	out.PlanCurrentStep = truncateLiveActivityText(out.PlanCurrentStep, maxChars)
	out.ActiveTool = truncateLiveActivityText(out.ActiveTool, maxChars)
	out.Title = truncateLiveActivityText(out.Title, maxChars)
	for i := range out.Rows {
		out.Rows[i].Title = truncateLiveActivityText(out.Rows[i].Title, maxChars)
	}
	return out
}

func truncateLiveActivityText(s string, maxChars int) string {
	s = strings.TrimSpace(s)
	if s == "" || maxChars <= 1 || utf8.RuneCountInString(s) <= maxChars {
		return s
	}
	runes := []rune(s)
	head := strings.TrimRight(string(runes[:maxChars-1]), " \t\r\n\v\f")
	return head + "…"
}

// ComputeLiveActivityState derives the unified Live Activity snapshot for iOS
// ActivityKit (Dynamic Island) and Android Live Updates from StateSnapshot.
// Priority: sessions waiting for approval > waiting for input > running sessions
// (newest UpdatedAt first within each bucket). StateSnapshot.Sessions already
// contains only active (non-archived) sessions.
func ComputeLiveActivityState(snap StateSnapshot) LiveActivitySnapshot {
	out := LiveActivitySnapshot{
		Status: LiveStatusIdle,
	}

	projectMap := indexProjectsByID(snap.Projects)
	worktreeMap := indexWorktreesByID(snap.Worktrees)
	hostNames := indexHostNamesByID(snap.Hosts)

	sessions := make([]protocol.Session, 0, len(snap.Sessions))
	sessionPresent := make(map[string]bool, len(snap.Sessions))
	for _, sess := range snap.Sessions {
		if strings.TrimSpace(sess.ID) == "" {
			continue
		}
		// Always mark known sessions present before checking Muted or Ephemeral so
		// approvals belonging to a muted/ephemeral session are never misclassified as orphan approvals.
		sessionPresent[sess.ID] = true
		if sess.Muted {
			continue
		}
		if sess.Ephemeral {
			if sess.Status != protocol.SessionWaitingApproval && len(snap.Approvals[sess.ID]) == 0 {
				continue
			}
		}
		sessions = append(sessions, sess)
	}
	sortSessionsByUpdatedDesc(sessions)

	type waitingSessionItem struct {
		sess      protocol.Session
		phase     string
		approvals []protocol.ApprovalRequest
	}
	var (
		waitingApprovalItems []waitingSessionItem
		waitingInputItems    []waitingSessionItem
		runningSessions      []protocol.Session
		bgWaitingSessions    []protocol.Session
		errorSessions        []protocol.Session
		idleSessions         []protocol.Session
		totalApprovals       int
	)
	activeSubsByParent := BuildActiveSubagentsByParent(snap)

	for _, sess := range sessions {
		approvals := sortedSessionApprovals(snap.Approvals[sess.ID])
		sessApprovals := len(approvals)
		effectiveApprovals := max(sess.UnreadApprovals, sessApprovals)
		needsApproval := sess.Status == protocol.SessionWaitingApproval || effectiveApprovals > 0
		if needsApproval {
			if effectiveApprovals == 0 {
				effectiveApprovals = 1
			}
			totalApprovals += effectiveApprovals
			if len(approvals) > 0 && isApprovalQuestion(approvals[0]) {
				waitingInputItems = append(waitingInputItems, waitingSessionItem{
					sess:      sess,
					phase:     LivePhaseWaitingInput,
					approvals: approvals,
				})
			} else {
				waitingApprovalItems = append(waitingApprovalItems, waitingSessionItem{
					sess:      sess,
					phase:     LivePhaseWaitingApproval,
					approvals: approvals,
				})
			}
			continue
		}
		switch {
		case sess.Status == protocol.SessionError:
			errorSessions = append(errorSessions, sess)
		case IsSessionEffectivelyRunning(sess, snap.Timelines[sess.ID]):
			runningSessions = append(runningSessions, sess)
		default:
			rollup := RollupParentActiveSubagents(activeSubsByParent, sess.ID)
			switch {
			case rollup.Count > 0 && rollup.BackgroundCount < rollup.Count:
				runningSessions = append(runningSessions, sess)
			case rollup.Count > 0 || ResolveBackgroundActivitySummary(sess).Active:
				bgWaitingSessions = append(bgWaitingSessions, sess)
			default:
				idleSessions = append(idleSessions, sess)
			}
		}
	}

	waitingItems := make([]waitingSessionItem, 0, len(waitingApprovalItems)+len(waitingInputItems))
	waitingItems = append(waitingItems, waitingApprovalItems...)
	waitingItems = append(waitingItems, waitingInputItems...)

	// Count any orphan approval requests whose session metadata is not yet projected.
	type orphanApprovalEntry struct {
		sid string
		req protocol.ApprovalRequest
	}
	var orphanEntries []orphanApprovalEntry
	for sid, list := range snap.Approvals {
		if !sessionPresent[sid] && len(list) > 0 {
			totalApprovals += len(list)
			for _, req := range list {
				entrySID := strings.TrimSpace(req.SessionID)
				if entrySID == "" {
					entrySID = strings.TrimSpace(sid)
				}
				orphanEntries = append(orphanEntries, orphanApprovalEntry{
					sid: entrySID,
					req: req,
				})
			}
		}
	}
	sort.Slice(orphanEntries, func(i, j int) bool {
		a, b := orphanEntries[i].req, orphanEntries[j].req
		if a.CreatedAt.Equal(b.CreatedAt) {
			if a.ApprovalID == b.ApprovalID {
				return orphanEntries[i].sid < orphanEntries[j].sid
			}
			return a.ApprovalID < b.ApprovalID
		}
		return a.CreatedAt.Before(b.CreatedAt)
	})

	var orphanSessionRows []LiveActivityRow
	seenOrphanSID := make(map[string]bool)
	for _, entry := range orphanEntries {
		if seenOrphanSID[entry.sid] {
			continue
		}
		seenOrphanSID[entry.sid] = true
		phase := LivePhaseWaitingApproval
		if isApprovalQuestion(entry.req) {
			phase = LivePhaseWaitingInput
		}
		title := summarizeApprovalRequest(entry.req)
		if title == "" {
			title = entry.sid
		}
		var ts int64
		if !entry.req.CreatedAt.IsZero() {
			ts = entry.req.CreatedAt.UTC().UnixMilli()
		}
		orphanSessionRows = append(orphanSessionRows, LiveActivityRow{
			SessionID:       entry.sid,
			Title:           title,
			Phase:           phase,
			UpdatedAtUnixMs: ts,
		})
	}

	buildSessionRow := func(sess protocol.Session, phase string, approvals []protocol.ApprovalRequest) LiveActivityRow {
		projectName := ""
		if proj, ok := projectMap[sess.ProjectID]; ok {
			projectName = strings.TrimSpace(proj.Name)
		}
		title := strings.TrimSpace(sess.Title)
		if title == "" {
			if len(approvals) > 0 {
				title = summarizeApprovalRequest(approvals[0])
			}
			if title == "" {
				title = sess.ID
			}
		}
		latestTS := sess.UpdatedAt
		if len(approvals) > 0 && approvals[0].CreatedAt.After(latestTS) {
			latestTS = approvals[0].CreatedAt
		}
		var ts int64
		if !latestTS.IsZero() {
			ts = latestTS.UTC().UnixMilli()
		}
		return LiveActivityRow{
			SessionID:       sess.ID,
			HostName:        resolveHostDisplayName(sess.HostID, hostNames),
			ProjectName:     projectName,
			Title:           title,
			Harness:         sess.Harness,
			Phase:           phase,
			UpdatedAtUnixMs: ts,
		}
	}

	attentionCount := len(waitingItems) + len(orphanSessionRows)
	activeCount := attentionCount + len(runningSessions) + len(bgWaitingSessions)
	hasActive := activeCount > 0

	var rows []LiveActivityRow
	appendRow := func(row LiveActivityRow) {
		if len(rows) < maxLiveActivityRows {
			rows = append(rows, row)
		}
	}
	switch {
	case hasActive:
		for _, item := range waitingItems {
			appendRow(buildSessionRow(item.sess, item.phase, item.approvals))
		}
		for _, row := range orphanSessionRows {
			appendRow(row)
		}
		for _, sess := range runningSessions {
			appendRow(buildSessionRow(sess, LivePhaseRunning, nil))
		}
		for _, sess := range bgWaitingSessions {
			appendRow(buildSessionRow(sess, LivePhaseWaitingBackground, nil))
		}
	case len(errorSessions) > 0:
		for _, sess := range errorSessions {
			appendRow(buildSessionRow(sess, LivePhaseFailed, nil))
		}
	case len(idleSessions) > 0:
		appendRow(buildSessionRow(idleSessions[0], LivePhaseCompleted, nil))
	}

	failedCount := 0
	for _, row := range rows {
		if row.Phase == LivePhaseFailed {
			failedCount++
		}
	}

	out.PendingApprovalCount = totalApprovals
	out.RunningSessionCount = len(runningSessions)
	out.BackgroundCount = len(bgWaitingSessions)
	out.Rows = rows
	out.ActiveCount = activeCount
	out.AttentionCount = attentionCount
	out.FailedCount = failedCount

	resolvePrimaryPhase := func(status string) string {
		if len(rows) > 0 {
			return rows[0].Phase
		}
		if status == LiveStatusError {
			return LivePhaseFailed
		}
		return LivePhaseCompleted
	}

	var (
		primary    *protocol.Session
		liveStatus = LiveStatusIdle
		active     = false
	)
	switch {
	case len(waitingItems) > 0:
		primary = &waitingItems[0].sess
		liveStatus = LiveStatusWaitingApproval
		active = true
	case len(orphanEntries) > 0:
		top := orphanEntries[0]
		out.Active = true
		out.SessionID = top.req.SessionID
		if out.SessionID == "" {
			out.SessionID = top.sid
		}
		out.Status = LiveStatusWaitingApproval
		out.TopApprovalBoundary = string(protocol.ClassifyApprovalBoundary(top.req, ""))
		out.TopApprovalSummary = summarizeApprovalRequest(top.req)
		if !top.req.CreatedAt.IsZero() {
			out.UpdatedAtUnixMs = top.req.CreatedAt.UTC().UnixMilli()
		}
		out.PrimaryPhase = resolvePrimaryPhase(out.Status)
		return finalizeLiveActivitySnapshot(out)
	case len(runningSessions) > 0:
		primary = &runningSessions[0]
		liveStatus = LiveStatusRunning
		active = true
	case len(bgWaitingSessions) > 0:
		primary = &bgWaitingSessions[0]
		liveStatus = LiveStatusWaitingBackground
		active = true
		bgSum := ResolveBackgroundActivitySummary(*primary)
		out.BackgroundKind = string(bgSum.PrimaryKind)
		out.BackgroundStartedAtMs = bgSum.EarliestStartedAtMs
	case len(errorSessions) > 0:
		primary = &errorSessions[0]
		liveStatus = LiveStatusError
		active = false
	case len(idleSessions) > 0:
		primary = &idleSessions[0]
		liveStatus = LiveStatusIdle
		active = false
	default:
		out.PrimaryPhase = resolvePrimaryPhase(out.Status)
		return finalizeLiveActivitySnapshot(out)
	}

	out.Active = active
	out.SessionID = primary.ID
	out.HostName = resolveHostDisplayName(primary.HostID, hostNames)
	if proj, ok := projectMap[primary.ProjectID]; ok {
		out.ProjectName = strings.TrimSpace(proj.Name)
	}
	out.Title = primary.Title
	out.Harness = primary.Harness
	out.Status = liveStatus
	out.ActiveTool = resolveActiveToolForSession(snap, primary.ID)

	planSteps := snap.Plans[primary.ID]
	out.PlanTotal = len(planSteps)
	for _, step := range planSteps {
		if strings.EqualFold(strings.TrimSpace(step.Status), "done") {
			out.PlanDone++
		}
	}
	out.PlanCurrentStep = resolveCurrentPlanStepTitle(planSteps)

	latestTS := primary.UpdatedAt
	var approvals []protocol.ApprovalRequest
	if len(waitingItems) > 0 {
		approvals = waitingItems[0].approvals
	} else {
		approvals = sortedSessionApprovals(snap.Approvals[primary.ID])
	}
	if len(approvals) > 0 {
		top := approvals[0]
		wsRoot := resolveSessionWorkspaceRoot(*primary, projectMap, worktreeMap)
		out.TopApprovalBoundary = string(protocol.ClassifyApprovalBoundary(top, wsRoot))
		out.TopApprovalSummary = summarizeApprovalRequest(top)
		if top.CreatedAt.After(latestTS) {
			latestTS = top.CreatedAt
		}
	}
	if !latestTS.IsZero() {
		out.UpdatedAtUnixMs = latestTS.UTC().UnixMilli()
	}
	out.PrimaryPhase = resolvePrimaryPhase(out.Status)
	return finalizeLiveActivitySnapshot(out)
}

// --- Presenter internal helpers ---

func sortPositiveSeqSlots[T any](items []T, seqOf func(T) uint64) {
	if len(items) <= 1 {
		return
	}
	allSeq := true
	pos := make([]int, 0, len(items))
	sequenced := make([]T, 0, len(items))
	for i, it := range items {
		if seqOf(it) > 0 {
			pos = append(pos, i)
			sequenced = append(sequenced, it)
		} else {
			allSeq = false
		}
	}
	if len(sequenced) <= 1 {
		return
	}
	if allSeq {
		sort.SliceStable(items, func(i, j int) bool {
			return seqOf(items[i]) < seqOf(items[j])
		})
		return
	}
	sort.SliceStable(sequenced, func(i, j int) bool {
		return seqOf(sequenced[i]) < seqOf(sequenced[j])
	})
	for k, idx := range pos {
		items[idx] = sequenced[k]
	}
}

func orderMessagesForPresenter(in []TimelineMessage) []TimelineMessage {
	if len(in) == 0 {
		return nil
	}
	out := make([]TimelineMessage, len(in))
	for i, m := range in {
		out[i] = cloneTimelineMessage(m)
	}
	sortPositiveSeqSlots(out, func(m TimelineMessage) uint64 { return m.Seq })
	return out
}

func orderThoughtsForPresenter(in []ThoughtBlock) []ThoughtBlock {
	if len(in) == 0 {
		return nil
	}
	out := slices.Clone(in)
	sortPositiveSeqSlots(out, func(tb ThoughtBlock) uint64 { return tb.Seq })
	return out
}

func orderToolCallsForPresenter(in []ToolCallState) []ToolCallState {
	if len(in) == 0 {
		return nil
	}
	out := cloneToolCallSlice(in)
	sortPositiveSeqSlots(out, func(tc ToolCallState) uint64 { return tc.Seq })
	return out
}

// EphemeralSubagentCardChildIDs returns the set of child session IDs that already
// have a parent-embedded ephemeral subagent WorkLogEntry card (Kind == "subagent"
// with Subagent.Ephemeral == true). Outgoing PeerMsgSpawn cards targeting these
// hidden ephemeral workers are redundant with the richer Colleague Card UI.
func EphemeralSubagentCardChildIDs(workLogs []protocol.WorkLogPayload) map[string]struct{} {
	var out map[string]struct{}
	for _, wl := range workLogs {
		if !strings.EqualFold(strings.TrimSpace(wl.Kind), "subagent") || wl.Subagent == nil || !wl.Subagent.Ephemeral {
			continue
		}
		cid := strings.TrimSpace(wl.Subagent.ChildSessionID)
		if cid == "" {
			continue
		}
		if out == nil {
			out = make(map[string]struct{})
		}
		out[cid] = struct{}{}
	}
	return out
}

// IsSubsumedEphemeralSpawnPeerMessage reports whether pm is an outgoing PeerMsgSpawn
// from selfSessionID targeting an ephemeral child session already rendered as a
// dedicated parent-embedded Colleague Card in selfSessionID's timeline.
func IsSubsumedEphemeralSpawnPeerMessage(
	selfSessionID string,
	pm protocol.PeerMessage,
	ephemeralChildIDs map[string]struct{},
) bool {
	if pm.Kind != protocol.PeerMsgSpawn || len(ephemeralChildIDs) == 0 {
		return false
	}
	selfID := strings.TrimSpace(selfSessionID)
	fromID := strings.TrimSpace(pm.FromSessionID)
	toID := strings.TrimSpace(pm.ToSessionID)
	if selfID == "" || fromID != selfID || toID == "" {
		return false
	}
	_, covered := ephemeralChildIDs[toID]
	return covered
}

func sortTimestampAndSeqSlots[T any](items []T, tsOf func(T) time.Time, seqOf func(T) uint64) {
	if len(items) <= 1 {
		return
	}
	allTS := true
	allSeq := true
	for _, it := range items {
		if tsOf(it).IsZero() {
			allTS = false
		}
		if seqOf(it) == 0 {
			allSeq = false
		}
	}
	tsLess := func(a, b T) bool {
		ta, tb := tsOf(a), tsOf(b)
		if !ta.Equal(tb) {
			return ta.Before(tb)
		}
		sa, sb := seqOf(a), seqOf(b)
		if sa == 0 {
			sa = ^uint64(0)
		}
		if sb == 0 {
			sb = ^uint64(0)
		}
		return sa < sb
	}
	switch {
	case allTS:
		sort.SliceStable(items, func(i, j int) bool {
			return tsLess(items[i], items[j])
		})
	case allSeq:
		sort.SliceStable(items, func(i, j int) bool {
			return seqOf(items[i]) < seqOf(items[j])
		})
	default:
		// Sort items with timestamps across their own slots and un-timestamped items
		// with positive seqs across their own slots so a single Seq==0/zero-TS entry
		// never aborts sorting the remaining items.
		var tsPos, seqPos []int
		var withTS, withSeqOnly []T
		for i, it := range items {
			if !tsOf(it).IsZero() {
				tsPos = append(tsPos, i)
				withTS = append(withTS, it)
			} else if seqOf(it) > 0 {
				seqPos = append(seqPos, i)
				withSeqOnly = append(withSeqOnly, it)
			}
		}
		if len(withTS) > 1 {
			sort.SliceStable(withTS, func(i, j int) bool {
				return tsLess(withTS[i], withTS[j])
			})
			for k, idx := range tsPos {
				items[idx] = withTS[k]
			}
		}
		if len(withSeqOnly) > 1 {
			sort.SliceStable(withSeqOnly, func(i, j int) bool {
				return seqOf(withSeqOnly[i]) < seqOf(withSeqOnly[j])
			})
			for k, idx := range seqPos {
				items[idx] = withSeqOnly[k]
			}
		}
	}
}

func orderPeerMessagesForPresenter(in []protocol.PeerMessage) []protocol.PeerMessage {
	if len(in) == 0 {
		return nil
	}
	out := make([]protocol.PeerMessage, len(in))
	for i, pm := range in {
		out[i] = clonePeerMessage(pm)
	}
	sortTimestampAndSeqSlots(
		out,
		func(pm protocol.PeerMessage) time.Time { return pm.CreatedAt },
		func(pm protocol.PeerMessage) uint64 { return pm.DeliveredSeq },
	)
	return out
}

func effectiveMessageOrderAnchor(m TimelineMessage) (uint64, time.Time) {
	seq := m.Seq
	if m.LastSeq > seq {
		seq = m.LastSeq
	}
	ts := m.Timestamp
	if !m.UpdatedAt.IsZero() && (ts.IsZero() || m.UpdatedAt.After(ts)) {
		ts = m.UpdatedAt
	}
	return seq, ts
}

func peerBeforeNormal(pSeq uint64, pTs time.Time, nSeq uint64, nTs time.Time) bool {
	if !pTs.IsZero() && !nTs.IsZero() && !pTs.Equal(nTs) {
		return pTs.Before(nTs)
	}
	if pSeq > 0 && nSeq > 0 && pSeq != nSeq {
		return pSeq < nSeq
	}
	return false
}

func peerEntryBeforeNormalEntry(p, n indexedTimelineEntry) bool {
	if !p.ts.IsZero() && !n.ts.IsZero() && !p.ts.Equal(n.ts) {
		return p.ts.Before(n.ts)
	}
	if p.seq > 0 && n.seq > 0 && p.seq != n.seq {
		return p.seq < n.seq
	}
	// When a peer-woken or peer-steered card shares the exact anchor timestamp/seq of an
	// assistant block (e.g., synthetic worklog placeholder anchored on lastUserSeq/lastUserTS),
	// place the triggering peer card directly before the assistant block.
	if (p.item.PeerWokeTurn || p.item.PeerSteeredTurn) && n.item.Kind == TimelineKindAssistantTurn {
		return true
	}
	return false
}

func orderIndexedTimelineEntries(entries []indexedTimelineEntry) {
	sortTimestampAndSeqSlots(
		entries,
		func(e indexedTimelineEntry) time.Time { return e.ts },
		func(e indexedTimelineEntry) uint64 { return e.seq },
	)
}

func mergeOrderedTimelineEntries(a, b []indexedTimelineEntry) []indexedTimelineEntry {
	if len(b) == 0 {
		return a
	}
	if len(a) == 0 {
		return b
	}
	out := make([]indexedTimelineEntry, 0, len(a)+len(b))
	ai, bi := 0, 0
	for ai < len(a) && bi < len(b) {
		if peerBeforeNormal(b[bi].seq, b[bi].ts, a[ai].seq, a[ai].ts) {
			out = append(out, b[bi])
			bi++
		} else {
			out = append(out, a[ai])
			ai++
		}
	}
	out = append(out, a[ai:]...)
	out = append(out, b[bi:]...)
	return out
}

func splitToolCallsByActivity(all []ToolCallState) (active []ToolCallState, completed []ToolCallState) {
	for _, tc := range all {
		if IsToolCallActive(tc.Status) {
			active = append(active, tc)
		} else {
			completed = append(completed, tc)
		}
	}
	return active, completed
}

func splitWorkLogs(entries []protocol.WorkLogPayload) (pinnedSubagents []protocol.WorkLogPayload, regular []protocol.WorkLogPayload, hasActive bool) {
	for _, wl := range entries {
		cp := wl
		cp.FilePaths = slices.Clone(wl.FilePaths)
		cp.Subagent = cloneSubagentRunMeta(wl.Subagent)
		if IsToolCallActive(wl.Status) {
			hasActive = true
		}
		if strings.EqualFold(strings.TrimSpace(wl.Kind), "subagent") || wl.Subagent != nil {
			pinnedSubagents = append(pinnedSubagents, cp)
		} else {
			regular = append(regular, cp)
		}
	}
	return pinnedSubagents, regular, hasActive
}

func summarizeDiffTotals(diff protocol.DiffUpdatedPayload) (additions int, deletions int) {
	for _, f := range diff.Files {
		if f.Additions > 0 {
			additions += f.Additions
		}
		if f.Deletions > 0 {
			deletions += f.Deletions
		}
	}
	if additions == 0 && diff.TotalAdditions > 0 {
		additions = diff.TotalAdditions
	}
	if deletions == 0 && diff.TotalDeletions > 0 {
		deletions = diff.TotalDeletions
	}
	return additions, deletions
}

func resolveHarness(candidates ...protocol.HarnessKind) protocol.HarnessKind {
	for _, h := range candidates {
		if strings.TrimSpace(string(h)) != "" {
			return h
		}
	}
	return ""
}

func hasUncompletedThought(list []ThoughtBlock) bool {
	for _, tb := range list {
		if !tb.Completed {
			return true
		}
	}
	return false
}

func firstThoughtSeq(list []ThoughtBlock) uint64 {
	for _, tb := range list {
		if tb.Seq > 0 {
			return tb.Seq
		}
	}
	return 0
}

func firstToolSeq(list []ToolCallState) uint64 {
	for _, tc := range list {
		if tc.Seq > 0 {
			return tc.Seq
		}
	}
	return 0
}

func firstThoughtTime(list []ThoughtBlock) time.Time {
	for _, tb := range list {
		if !tb.Timestamp.IsZero() {
			return tb.Timestamp
		}
	}
	return time.Time{}
}

func firstToolTime(list []ToolCallState) time.Time {
	for _, tc := range list {
		if !tc.Timestamp.IsZero() {
			return tc.Timestamp
		}
	}
	return time.Time{}
}

func minPositiveSeq(a, b uint64) uint64 {
	switch {
	case a > 0 && b > 0:
		return min(a, b)
	case a > 0:
		return a
	default:
		return b
	}
}

func earliestNonZeroTime(a, b time.Time) time.Time {
	switch {
	case !a.IsZero() && !b.IsZero():
		if a.Before(b) {
			return a
		}
		return b
	case !a.IsZero():
		return a
	default:
		return b
	}
}

func cloneTimelineMessage(m TimelineMessage) TimelineMessage {
	cp := m
	cp.Attachments = slices.Clone(m.Attachments)
	cp.Annotations = slices.Clone(m.Annotations)
	return cp
}

func cloneToolCallSlice(in []ToolCallState) []ToolCallState {
	if len(in) == 0 {
		return nil
	}
	out := make([]ToolCallState, len(in))
	for i, tc := range in {
		cp := tc
		cp.Input = bytes.Clone(tc.Input)
		cp.Locations = slices.Clone(tc.Locations)
		out[i] = cp
	}
	return out
}

func cloneSessionError(in *protocol.SessionErrorPayload) *protocol.SessionErrorPayload {
	if in == nil {
		return nil
	}
	cp := *in
	if in.Error.Args != nil {
		cp.Error.Args = maps.Clone(in.Error.Args)
	}
	return &cp
}

func indexProjectsByID(projects []protocol.Project) map[string]protocol.Project {
	out := make(map[string]protocol.Project, len(projects))
	for _, p := range projects {
		if id := strings.TrimSpace(p.ID); id != "" {
			out[id] = p
		}
	}
	return out
}

func indexWorktreesByID(worktrees map[string][]protocol.WorktreeInfo) map[string]protocol.WorktreeInfo {
	out := make(map[string]protocol.WorktreeInfo)
	for _, list := range worktrees {
		for _, wt := range list {
			if id := strings.TrimSpace(wt.ID); id != "" {
				out[id] = wt
			}
		}
	}
	return out
}

func indexHostNamesByID(hosts []HostState) map[string]string {
	out := make(map[string]string, len(hosts))
	for _, hs := range hosts {
		id := strings.TrimSpace(hs.Host.ID)
		if id == "" {
			continue
		}
		name := strings.TrimSpace(hs.Host.Name)
		if name == "" {
			name = id
		}
		out[id] = name
	}
	return out
}

func resolveHostDisplayName(hostID string, hostNames map[string]string) string {
	hid := strings.TrimSpace(hostID)
	if hid == "" {
		return ""
	}
	if name, ok := hostNames[hid]; ok && name != "" {
		return name
	}
	return hid
}

func resolveSessionProjectName(
	sess protocol.Session,
	projectMap map[string]protocol.Project,
	hostNames map[string]string,
) string {
	if proj, ok := projectMap[sess.ProjectID]; ok {
		if name := strings.TrimSpace(proj.Name); name != "" {
			return name
		}
	}
	if name := hostNames[sess.HostID]; name != "" {
		return name
	}
	return ""
}

func resolveSessionSourceBranch(
	snap StateSnapshot,
	sess protocol.Session,
	projectMap map[string]protocol.Project,
	worktreeMap map[string]protocol.WorktreeInfo,
) string {
	if proj, ok := projectMap[sess.ProjectID]; ok && !proj.IsGit() {
		return ""
	}
	if sess.SourceContext != nil {
		if b := strings.TrimSpace(sess.SourceContext.Branch); b != "" {
			return b
		}
	}
	if wt, ok := worktreeMap[sess.WorktreeID]; ok {
		if b := strings.TrimSpace(wt.Branch); b != "" {
			return b
		}
	}
	if pres, ok := snap.PeerPresences[sess.ID]; ok {
		if b := strings.TrimSpace(pres.Branch); b != "" {
			return b
		}
	}
	if proj, ok := projectMap[sess.ProjectID]; ok {
		if b := strings.TrimSpace(proj.DefaultBranch); b != "" {
			return b
		}
	}
	return ""
}

func resolveSessionWorkspaceRoot(
	sess protocol.Session,
	projectMap map[string]protocol.Project,
	worktreeMap map[string]protocol.WorktreeInfo,
) string {
	if sess.SourceContext != nil {
		if p := strings.TrimSpace(sess.SourceContext.WorktreePath); p != "" {
			return p
		}
	}
	if wt, ok := worktreeMap[sess.WorktreeID]; ok {
		if p := strings.TrimSpace(wt.Path); p != "" {
			return p
		}
	}
	if proj, ok := projectMap[sess.ProjectID]; ok {
		if p := strings.TrimSpace(proj.RootPath); p != "" {
			return p
		}
	}
	if sess.SourceContext != nil {
		if p := strings.TrimSpace(sess.SourceContext.RepoRoot); p != "" {
			return p
		}
	}
	return ""
}

func resolveSessionDiffCounts(snap StateSnapshot, sess protocol.Session) (additions, deletions int) {
	if !snap.IsGitProject(sess.ProjectID) {
		return 0, 0
	}
	if d, ok := snap.Diffs[sess.ID]; ok {
		return summarizeDiffTotals(d)
	}
	if wtID := strings.TrimSpace(sess.WorktreeID); wtID != "" {
		if d, ok := snap.DiffForWorktree(wtID); ok {
			return summarizeDiffTotals(d)
		}
	}
	return sess.Additions, sess.Deletions
}

func sortedSessionApprovals(list []protocol.ApprovalRequest) []protocol.ApprovalRequest {
	if len(list) == 0 {
		return nil
	}
	out := make([]protocol.ApprovalRequest, len(list))
	for i, req := range list {
		out[i] = cloneApprovalRequest(req)
	}
	sortApprovalsChrono(out)
	return out
}

func sortApprovalsChrono(list []protocol.ApprovalRequest) {
	if len(list) <= 1 {
		return
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].CreatedAt.Equal(list[j].CreatedAt) {
			return list[i].ApprovalID < list[j].ApprovalID
		}
		return list[i].CreatedAt.Before(list[j].CreatedAt)
	})
}

func isApprovalQuestion(req protocol.ApprovalRequest) bool {
	return req.Kind == protocol.ApprovalQuestion ||
		req.Boundary == protocol.BoundaryQuestion ||
		len(req.Questions) > 0
}

func summarizeApprovalRequest(req protocol.ApprovalRequest) string {
	if req.Kind == protocol.ApprovalQuestion || len(req.Questions) > 0 {
		for _, q := range req.Questions {
			if s := strings.TrimSpace(q.Question); s != "" {
				return s
			}
			if s := strings.TrimSpace(q.Header); s != "" {
				return s
			}
		}
		if s := strings.TrimSpace(req.Title); s != "" {
			return s
		}
		if s := strings.TrimSpace(req.Message); s != "" {
			return s
		}
	}
	if s := strings.TrimSpace(req.Command); s != "" {
		return s
	}
	if s := strings.TrimSpace(req.FilePath); s != "" {
		return s
	}
	for _, fp := range req.FilePaths {
		if s := strings.TrimSpace(fp); s != "" {
			return s
		}
	}
	if s := strings.TrimSpace(req.ReasonCode); s != "" {
		return s
	}
	return strings.TrimSpace(string(req.Kind))
}

func summarizeSessionError(errPayload *protocol.SessionErrorPayload) string {
	if errPayload == nil {
		return ""
	}
	if msg := strings.TrimSpace(errPayload.Error.Message); msg != "" {
		return msg
	}
	return strings.TrimSpace(string(errPayload.Error.ErrorCode))
}

func resolveActiveToolForSession(snap StateSnapshot, sessionID string) string {
	if tl := snap.Timelines[sessionID]; tl != nil {
		for i := len(tl.ToolCalls) - 1; i >= 0; i-- {
			tc := tl.ToolCalls[i]
			if IsToolCallActive(tc.Status) {
				if name := strings.TrimSpace(tc.Name); name != "" {
					return name
				}
				if kind := strings.TrimSpace(tc.Kind); kind != "" {
					return kind
				}
			}
		}
		for i := len(tl.WorkLog) - 1; i >= 0; i-- {
			wl := tl.WorkLog[i]
			if IsToolCallActive(wl.Status) {
				if title := strings.TrimSpace(wl.Title); title != "" {
					return title
				}
				if kind := strings.TrimSpace(wl.Kind); kind != "" {
					return kind
				}
			}
		}
	}
	if pres, ok := snap.PeerPresences[sessionID]; ok {
		if tool := strings.TrimSpace(pres.ActiveTool); tool != "" {
			return tool
		}
	}
	return ""
}

func resolveCurrentPlanStepTitle(steps []protocol.PlanStep) string {
	for _, step := range steps {
		if strings.EqualFold(strings.TrimSpace(step.Status), "in_progress") {
			return strings.TrimSpace(step.Title)
		}
	}
	for _, step := range steps {
		if strings.EqualFold(strings.TrimSpace(step.Status), "pending") {
			return strings.TrimSpace(step.Title)
		}
	}
	for _, step := range steps {
		if strings.EqualFold(strings.TrimSpace(step.Status), "failed") {
			return strings.TrimSpace(step.Title)
		}
	}
	return ""
}

func buildDefaultSquashCommitTitle(projectName, sessionTitle string) string {
	scope := sanitizeCommitScope(projectName)
	summary := firstNonBlankLineTruncated(sessionTitle, 72)
	if summary == "" {
		summary = "update changes"
	}
	return fmt.Sprintf("feat(%s): %s", scope, summary)
}

func sanitizeCommitScope(projectName string) string {
	raw := strings.ToLower(strings.TrimSpace(projectName))
	var b strings.Builder
	b.Grow(len(raw))
	lastDash := false
	for i := 0; i < len(raw); i++ {
		ch := raw[i]
		isValid := (ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') || ch == '.' || ch == '_' || ch == '-'
		if isValid {
			b.WriteByte(ch)
			lastDash = false
		} else if !lastDash {
			b.WriteByte('-')
			lastDash = true
		}
	}
	scope := strings.Trim(b.String(), "-")
	if scope == "" {
		return "workspace"
	}
	return scope
}

func firstNonBlankLineTruncated(raw string, maxRunes int) string {
	for _, line := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if maxRunes <= 0 || utf8.RuneCountInString(trimmed) <= maxRunes {
			return trimmed
		}
		runes := []rune(trimmed)
		return string(runes[:maxRunes])
	}
	return ""
}

func normalizeSlashPath(p string) string {
	return strings.ReplaceAll(p, `\`, "/")
}

func scoreWorktreeFileMatch(normPath, queryLower string) (int, bool) {
	if queryLower == "" {
		return 10, true
	}
	lower := strings.ToLower(normPath)
	isDir := strings.HasSuffix(lower, "/")
	trimmed := strings.TrimRight(lower, "/")
	base := trimmed
	if idx := strings.LastIndexByte(trimmed, '/'); idx >= 0 {
		base = trimmed[idx+1:]
	}
	if strings.HasSuffix(queryLower, "/") {
		if lower == queryLower {
			return 100, true
		}
		if isDir && base+"/" == queryLower {
			return 95, true
		}
		if strings.HasPrefix(lower, queryLower) {
			rest := strings.TrimRight(strings.TrimPrefix(lower, queryLower), "/")
			if rest != "" && !strings.ContainsRune(rest, '/') {
				return 85, true
			}
			return 65, true
		}
		if strings.Contains(lower, queryLower) {
			return 40, true
		}
		if isOrderedRuneSubsequence(lower, queryLower) {
			return 20, true
		}
		return 0, false
	}
	if base == queryLower {
		return 100, true
	}
	if trimmed == queryLower {
		return 95, true
	}
	if strings.HasPrefix(base, queryLower) {
		return 80, true
	}
	if strings.Contains(base, queryLower) {
		return 60, true
	}
	if strings.Contains(lower, queryLower) {
		return 40, true
	}

	if isOrderedRuneSubsequence(lower, queryLower) {
		return 20, true
	}
	return 0, false
}

func sessionMentionPriority(status protocol.SessionStatus) int {
	switch status {
	case protocol.SessionWaitingApproval, protocol.SessionRunning:
		return 2
	case protocol.SessionError:
		return 1
	case protocol.SessionIdle, protocol.SessionStopped:
		return 0
	default:
		return 0
	}
}

func scoreProjectSessionMatch(
	title string,
	branch string,
	sessionID string,
	harness protocol.HarnessKind,
	currentIntent string,
	activeTool string,
	queryLower string,
) (int, bool) {
	if queryLower == "" {
		return 10, true
	}

	best := 0
	updateBest := func(score int) {
		if score > best {
			best = score
		}
	}

	titleLower := strings.ToLower(title)
	if titleLower != "" {
		switch {
		case titleLower == queryLower:
			updateBest(100)
		case strings.HasPrefix(titleLower, queryLower):
			updateBest(85)
		case hasSessionWordPrefix(titleLower, queryLower):
			updateBest(75)
		case strings.Contains(titleLower, queryLower):
			updateBest(65)
		case isOrderedRuneSubsequence(titleLower, queryLower):
			updateBest(20)
		}
	}

	if branchLower := strings.ToLower(branch); branchLower != "" {
		switch {
		case strings.HasPrefix(branchLower, queryLower):
			updateBest(55)
		case strings.Contains(branchLower, queryLower):
			updateBest(45)
		}
	}

	if idLower := strings.ToLower(sessionID); idLower != "" {
		switch {
		case strings.HasPrefix(idLower, queryLower):
			updateBest(50)
		case strings.Contains(idLower, queryLower):
			updateBest(40)
		}
	}

	if matchesHarnessSearch(harness, queryLower) {
		updateBest(35)
	}

	intentLower := strings.ToLower(currentIntent)
	toolLower := strings.ToLower(activeTool)
	if (intentLower != "" && strings.Contains(intentLower, queryLower)) ||
		(toolLower != "" && strings.Contains(toolLower, queryLower)) {
		updateBest(30)
	}

	if best > 0 {
		return best, true
	}
	return 0, false
}

func hasSessionWordPrefix(lowerText, queryLower string) bool {
	if lowerText == "" || queryLower == "" {
		return false
	}
	prevDelim := false
	for i, r := range lowerText {
		if prevDelim && strings.HasPrefix(lowerText[i:], queryLower) {
			return true
		}
		prevDelim = r == ' ' || r == '/' || r == '-' || r == '_' || r == '.'
	}
	return false
}

func matchesHarnessSearch(harness protocol.HarnessKind, queryLower string) bool {
	if queryLower == "" {
		return false
	}
	raw := strings.ToLower(strings.TrimSpace(string(harness)))
	if raw == "" {
		return false
	}
	return protocol.HarnessSearchMatches(protocol.HarnessKind(raw), queryLower)
}

func isOrderedRuneSubsequence(lowerText, queryLower string) bool {
	if lowerText == "" || queryLower == "" {
		return false
	}
	qRunes := []rune(queryLower)
	qi := 0
	for _, r := range lowerText {
		if r == qRunes[qi] {
			qi++
			if qi == len(qRunes) {
				return true
			}
		}
	}
	return false
}
