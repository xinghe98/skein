package client

import (
	"bytes"
	"fmt"
	"maps"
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
	LiveStatusWaitingApproval = "waiting_approval"
	LiveStatusRunning         = "running"
	LiveStatusIdle            = "idle"
	LiveStatusError           = "error"
)

// LiveActivityPhase constants for multi-row Android Live Updates /
// ColorOS Fluid Cloud and iOS Dynamic Island cards.
const (
	LivePhaseRunning         = "running"
	LivePhaseWaitingApproval = "waiting_for_approval"
	LivePhaseWaitingInput    = "waiting_for_input"
	LivePhaseCompleted       = "completed"
	LivePhaseFailed          = "failed"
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
	Active               bool                 `json:"active"`
	SessionID            string               `json:"session_id"`
	HostName             string               `json:"host_name"`
	ProjectName          string               `json:"project_name"`
	Title                string               `json:"title"`
	Harness              protocol.HarnessKind `json:"harness"`
	Status               string               `json:"status"`
	ActiveTool           string               `json:"active_tool"`
	PlanDone             int                  `json:"plan_done"`
	PlanTotal            int                  `json:"plan_total"`
	PlanCurrentStep      string               `json:"plan_current_step"`
	PendingApprovalCount int                  `json:"pending_approval_count"`
	TopApprovalBoundary  string               `json:"top_approval_boundary"`
	TopApprovalSummary   string               `json:"top_approval_summary"`
	RunningSessionCount  int                  `json:"running_session_count"`
	UpdatedAtUnixMs      int64                `json:"updated_at_unix_ms"`
	Rows                 []LiveActivityRow    `json:"rows,omitempty"`
	ActiveCount          int                  `json:"active_count,omitempty"`
	AttentionCount       int                  `json:"attention_count,omitempty"`
	FailedCount          int                  `json:"failed_count,omitempty"`
	PrimaryPhase         string               `json:"primary_phase,omitempty"`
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

	thoughtsByTurn := make(map[string][]ThoughtBlock)
	var thoughtTurnOrder []string
	var unkeyedThoughts []ThoughtBlock
	for _, tb := range orderedThoughts {
		if strings.TrimSpace(tb.TurnID) != "" {
			if _, exists := thoughtsByTurn[tb.TurnID]; !exists {
				thoughtTurnOrder = append(thoughtTurnOrder, tb.TurnID)
			}
			thoughtsByTurn[tb.TurnID] = append(thoughtsByTurn[tb.TurnID], tb)
		} else {
			unkeyedThoughts = append(unkeyedThoughts, tb)
		}
	}

	toolsByTurn := make(map[string][]ToolCallState)
	var toolTurnOrder []string
	var unkeyedTools []ToolCallState
	for _, tc := range orderedTools {
		if strings.TrimSpace(tc.TurnID) != "" {
			if _, exists := toolsByTurn[tc.TurnID]; !exists {
				toolTurnOrder = append(toolTurnOrder, tc.TurnID)
			}
			toolsByTurn[tc.TurnID] = append(toolsByTurn[tc.TurnID], tc)
		} else {
			unkeyedTools = append(unkeyedTools, tc)
		}
	}

	harnessByTurn := make(map[string]protocol.HarnessKind)
	for _, msg := range orderedMessages {
		if strings.TrimSpace(msg.TurnID) != "" && msg.Harness != "" {
			harnessByTurn[msg.TurnID] = msg.Harness
		}
	}

	usedThoughtTurns := make(map[string]bool)
	usedToolTurns := make(map[string]bool)
	assistantTurnSeen := make(map[string]bool)
	normalEntries := make([]indexedTimelineEntry, 0, len(orderedMessages)+2)
	lastAssistantIdx := -1
	lastUserIdx := -1
	lastUserTurnID := ""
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

	isTurnCompleted := func(turnID string) bool {
		tid := strings.TrimSpace(turnID)
		if tid == "" || len(tl.Turns) == 0 {
			return false
		}
		summary, ok := tl.Turns[tid]
		return ok && summary.Completed
	}

	emitSyntheticAssistantForTurn := func(turnID string) {
		var turnThoughts []ThoughtBlock
		if !usedThoughtTurns[turnID] {
			if list := thoughtsByTurn[turnID]; len(list) > 0 {
				turnThoughts = slices.Clone(list)
				usedThoughtTurns[turnID] = true
			}
		}
		var turnTools []ToolCallState
		if !usedToolTurns[turnID] {
			if list := toolsByTurn[turnID]; len(list) > 0 {
				turnTools = cloneToolCallSlice(list)
				usedToolTurns[turnID] = true
			}
		}
		if len(turnThoughts) == 0 && len(turnTools) == 0 {
			return
		}

		activeTools, completedTools := splitToolCallsByActivity(turnTools)
		resolvedHarness := resolveHarness(harnessByTurn[turnID], sessionHarness)
		streaming := hasUncompletedThought(turnThoughts) ||
			len(activeTools) > 0 ||
			(isSessionRunning && !isTurnCompleted(turnID))

		seq := minPositiveSeq(firstThoughtSeq(turnThoughts), firstToolSeq(turnTools))
		ts := earliestNonZeroTime(firstThoughtTime(turnThoughts), firstToolTime(turnTools))

		if tid := strings.TrimSpace(turnID); tid != "" {
			assistantTurnSeen[tid] = true
		}

		block := TimelineRenderItem{
			Key:                    fmt.Sprintf("asst-pending-%s-%s", tl.SessionID, turnID),
			Kind:                   TimelineKindAssistantTurn,
			TurnID:                 turnID,
			Harness:                resolvedHarness,
			Thoughts:               turnThoughts,
			ToolCalls:              turnTools,
			ActiveToolCalls:        activeTools,
			CompletedToolCalls:     completedTools,
			IsStreaming:            streaming,
			IsSyntheticPlaceholder: true,
			PeerTrigger:            clonePeerTurnTrigger(peerTriggerByTurn[strings.TrimSpace(turnID)]),
		}
		if pendingPeerWake != nil && (pendingPeerWake.turnID == "" || pendingPeerWake.turnID == strings.TrimSpace(turnID)) {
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
			if strings.TrimSpace(pendingUserTurnID) != "" && pendingUserTurnID != msg.TurnID {
				emitSyntheticAssistantForTurn(pendingUserTurnID)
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

				if tid := strings.TrimSpace(msg.TurnID); tid != "" {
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
					keySeed := strings.TrimSpace(msg.TurnID)
					if keySeed == "" {
						keySeed = stableMsgKey
					}
					pendingPeerWake = &pendingPeerWakeState{
						turnID:  strings.TrimSpace(msg.TurnID),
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
			if tid := strings.TrimSpace(turnID); tid != "" {
				assistantTurnSeen[tid] = true
			}
			var turnThoughts []ThoughtBlock
			if strings.TrimSpace(turnID) != "" && !usedThoughtTurns[turnID] {
				usedThoughtTurns[turnID] = true
				turnThoughts = slices.Clone(thoughtsByTurn[turnID])
			}
			var turnTools []ToolCallState
			if strings.TrimSpace(turnID) != "" && !usedToolTurns[turnID] {
				usedToolTurns[turnID] = true
				turnTools = cloneToolCallSlice(toolsByTurn[turnID])
			}
			if strings.TrimSpace(turnID) != "" && turnID == pendingUserTurnID {
				pendingUserTurnID = ""
			}
			if pendingPeerWake != nil && (pendingPeerWake.turnID == "" || strings.TrimSpace(turnID) == "" || pendingPeerWake.turnID == strings.TrimSpace(turnID)) {
				pendingPeerWake = nil
			}
			activeTools, completedTools := splitToolCallsByActivity(turnTools)
			resolvedHarness := resolveHarness(msg.Harness, harnessByTurn[turnID], sessionHarness)
			streaming := msg.Streaming || hasUncompletedThought(turnThoughts) || len(activeTools) > 0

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
				IsStreaming:            streaming,
				IsSyntheticPlaceholder: false,
				PeerTrigger:            clonePeerTurnTrigger(peerTriggerByTurn[strings.TrimSpace(turnID)]),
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

	// Flush remaining unattached keyed thoughts/tools into synthetic placeholder turns
	// (critical for Turn 2+ before the assistant's first message.delta arrives).
	seenUnattached := make(map[string]bool)
	for _, turnID := range thoughtTurnOrder {
		if !usedThoughtTurns[turnID] && !seenUnattached[turnID] {
			seenUnattached[turnID] = true
			emitSyntheticAssistantForTurn(turnID)
		}
	}
	for _, turnID := range toolTurnOrder {
		if !usedToolTurns[turnID] && !seenUnattached[turnID] {
			seenUnattached[turnID] = true
			emitSyntheticAssistantForTurn(turnID)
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

	// Attach WorkLog entries (splitting subagent entries into PinnedSubagents).
	// When a trailing user turn arrived after the previous assistant turn, synthesize a
	// new streaming placeholder so WorkLogs never attach back onto an earlier turn.
	if len(tl.WorkLog) > 0 {
		pinnedSubagents, regularWorkLogs, hasActiveWorkLog := splitWorkLogs(tl.WorkLog)
		if lastAssistantIdx < 0 || lastUserIdx > lastAssistantIdx {
			turnKey := strings.TrimSpace(lastUserTurnID)
			if turnKey == "" {
				turnKey = fmt.Sprintf("wl-%d", len(tl.WorkLog))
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
			existing.PinnedSubagents = pinnedSubagents
			existing.RegularWorkLogs = regularWorkLogs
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

	// Attach per-turn token throughput and total token metrics to the final
	// assistant render item of each turn so multi-segment turns do not duplicate badges.
	lastAssistantByTurn := make(map[string]int)
	for i := range normalEntries {
		item := &normalEntries[i].item
		if item.Kind != TimelineKindAssistantTurn {
			continue
		}
		if tid := strings.TrimSpace(item.TurnID); tid != "" {
			lastAssistantByTurn[tid] = i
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
		item.TurnMetrics = ComputeTurnMetrics(item.Harness, summary, item.Message, item.Thoughts, item.IsStreaming)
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

	var (
		needsApprovalEntries []AttentionEntry
		needsErrorEntries    []AttentionEntry
		workingEntries       []AttentionEntry
		otherEntries         []AttentionEntry
	)

	for _, sess := range sessions {
		approvals := sortedSessionApprovals(snap.Approvals[sess.ID])
		unreadApprovals := max(sess.UnreadApprovals, len(approvals))
		needsApproval := sess.Status == protocol.SessionWaitingApproval || unreadApprovals > 0
		if sess.Ephemeral && !needsApproval {
			continue
		}
		isError := sess.Status == protocol.SessionError
		subRollup := RollupParentActiveSubagents(activeSubsByParent, sess.ID)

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
		}

		switch {
		case needsApproval:
			entry.ReasonKind = AttentionReasonApproval
			if len(approvals) > 0 {
				top := approvals[0]
				wsRoot := resolveSessionWorkspaceRoot(sess, projectMap, worktreeMap)
				entry.RiskBoundary = string(protocol.ClassifyApprovalBoundary(top, wsRoot))
				entry.ReasonSummary = summarizeApprovalRequest(top)
			}
			needsApprovalEntries = append(needsApprovalEntries, entry)

		case isError:
			entry.ReasonKind = AttentionReasonError
			if tl := snap.Timelines[sess.ID]; tl != nil && tl.LastError != nil {
				entry.ReasonSummary = summarizeSessionError(tl.LastError)
			}
			needsErrorEntries = append(needsErrorEntries, entry)

		case IsSessionEffectivelyRunning(sess, snap.Timelines[sess.ID]) || subRollup.Count > 0:
			workingEntries = append(workingEntries, entry)

		default:
			otherEntries = append(otherEntries, entry)
		}
	}

	buckets.NeedsYou = make([]AttentionEntry, 0, len(needsApprovalEntries)+len(needsErrorEntries))
	buckets.NeedsYou = append(buckets.NeedsYou, needsApprovalEntries...)
	buckets.NeedsYou = append(buckets.NeedsYou, needsErrorEntries...)
	if len(workingEntries) > 0 {
		buckets.Working = workingEntries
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

		branch := strings.TrimSpace(pres.Branch)
		if branch == "" {
			branch = strings.TrimSpace(wt.Branch)
		}
		if branch == "" {
			branch = strings.TrimSpace(wt.Name)
		}
		if branch == "" && sess.SourceContext != nil {
			branch = strings.TrimSpace(sess.SourceContext.Branch)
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
		case IsSessionEffectivelyRunning(sess, snap.Timelines[sess.ID]) || RollupParentActiveSubagents(activeSubsByParent, sess.ID).Count > 0:
			runningSessions = append(runningSessions, sess)
		default:
			idleSessions = append(idleSessions, sess)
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
	activeCount := attentionCount + len(runningSessions)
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
		return out
	case len(runningSessions) > 0:
		primary = &runningSessions[0]
		liveStatus = LiveStatusRunning
		active = true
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
		return out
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
	return out
}

// --- Presenter internal helpers ---

func orderMessagesForPresenter(in []TimelineMessage) []TimelineMessage {
	if len(in) == 0 {
		return nil
	}
	out := make([]TimelineMessage, len(in))
	allSeq := true
	for i, m := range in {
		out[i] = cloneTimelineMessage(m)
		if m.Seq == 0 {
			allSeq = false
		}
	}
	if allSeq && len(out) > 1 {
		sort.SliceStable(out, func(i, j int) bool {
			return out[i].Seq < out[j].Seq
		})
	}
	return out
}

func orderThoughtsForPresenter(in []ThoughtBlock) []ThoughtBlock {
	if len(in) == 0 {
		return nil
	}
	out := slices.Clone(in)
	allSeq := true
	for _, tb := range out {
		if tb.Seq == 0 {
			allSeq = false
			break
		}
	}
	if allSeq && len(out) > 1 {
		sort.SliceStable(out, func(i, j int) bool {
			return out[i].Seq < out[j].Seq
		})
	}
	return out
}

func orderToolCallsForPresenter(in []ToolCallState) []ToolCallState {
	if len(in) == 0 {
		return nil
	}
	out := cloneToolCallSlice(in)
	allSeq := true
	for _, tc := range out {
		if tc.Seq == 0 {
			allSeq = false
			break
		}
	}
	if allSeq && len(out) > 1 {
		sort.SliceStable(out, func(i, j int) bool {
			return out[i].Seq < out[j].Seq
		})
	}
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

func orderPeerMessagesForPresenter(in []protocol.PeerMessage) []protocol.PeerMessage {
	if len(in) == 0 {
		return nil
	}
	out := make([]protocol.PeerMessage, len(in))
	allSeq := true
	allTS := true
	for i, pm := range in {
		out[i] = clonePeerMessage(pm)
		if pm.DeliveredSeq == 0 {
			allSeq = false
		}
		if pm.CreatedAt.IsZero() {
			allTS = false
		}
	}
	if len(out) <= 1 {
		return out
	}
	switch {
	case allTS:
		sort.SliceStable(out, func(i, j int) bool {
			if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
				return out[i].CreatedAt.Before(out[j].CreatedAt)
			}
			if out[i].DeliveredSeq > 0 && out[j].DeliveredSeq > 0 && out[i].DeliveredSeq != out[j].DeliveredSeq {
				return out[i].DeliveredSeq < out[j].DeliveredSeq
			}
			return false
		})
	case allSeq:
		sort.SliceStable(out, func(i, j int) bool {
			return out[i].DeliveredSeq < out[j].DeliveredSeq
		})
	}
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
	if len(entries) <= 1 {
		return
	}
	allSeq := true
	allTS := true
	for _, e := range entries {
		if e.seq == 0 {
			allSeq = false
		}
		if e.ts.IsZero() {
			allTS = false
		}
	}
	switch {
	case allTS:
		sort.SliceStable(entries, func(i, j int) bool {
			if !entries[i].ts.Equal(entries[j].ts) {
				return entries[i].ts.Before(entries[j].ts)
			}
			if entries[i].seq > 0 && entries[j].seq > 0 && entries[i].seq != entries[j].seq {
				return entries[i].seq < entries[j].seq
			}
			return false
		})
	case allSeq:
		sort.SliceStable(entries, func(i, j int) bool {
			return entries[i].seq < entries[j].seq
		})
	}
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
	base := lower
	if idx := strings.LastIndexByte(lower, '/'); idx >= 0 {
		base = lower[idx+1:]
	}
	if base == queryLower {
		return 100, true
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
