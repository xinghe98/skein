package client

import (
	"strings"
	"unicode/utf8"

	"github.com/xinghe98/skein/pkg/protocol"
)

// TimelineLivePhase identifies the canonical in-flight phase rendered at the
// bottom of an active thread timeline across Desktop and Mobile frontends.
type TimelineLivePhase string

const (
	TimelineLivePhaseNone              TimelineLivePhase = ""
	TimelineLivePhaseWaitingApproval   TimelineLivePhase = "waiting_approval"
	TimelineLivePhaseWaitingQuestion   TimelineLivePhase = "waiting_question"
	TimelineLivePhaseWaitingBackground TimelineLivePhase = "waiting_background"
	TimelineLivePhaseStarting          TimelineLivePhase = "starting"
	TimelineLivePhaseRunningCommand    TimelineLivePhase = "running_command"
	TimelineLivePhaseEditingFiles      TimelineLivePhase = "editing_files"
	TimelineLivePhaseSearching         TimelineLivePhase = "searching"
	TimelineLivePhaseRunningSubagent   TimelineLivePhase = "running_subagent"
	TimelineLivePhaseRunningTool       TimelineLivePhase = "running_tool"
	TimelineLivePhaseThinking          TimelineLivePhase = "thinking"
	TimelineLivePhaseStreaming         TimelineLivePhase = "streaming"
	TimelineLivePhaseWorking           TimelineLivePhase = "working"
)

const defaultLiveStatusDetailMaxRunes = 64

// TimelineLiveStatusInput captures the minimal cross-platform state needed to
// determine the bottom live status indicator before a turn completes (or while
// waiting asynchronously on background tasks/subagents/timers/peer watches).
type TimelineLiveStatusInput struct {
	SessionStatus         protocol.SessionStatus
	Archived              bool
	IsRunning             bool
	HasPendingApproval    bool
	IsQuestionApproval    bool
	IsStartingSession     bool
	HasActiveThought      bool
	HasActiveActivity     bool
	ActiveActivityCat     ActivityCategory
	ActiveActivityKind    string
	ActiveActivityName    string
	ActiveActivityTitle   string
	ActiveActivityCount   int
	HasStreamingContent   bool
	LatestThoughtSeq      uint64
	LatestMessageSeq      uint64
	ActiveToolFallback    string
	BackgroundSubagents   int
	BackgroundTools       int
	BackgroundKind        protocol.BackgroundActivityKind
	BackgroundTitle       string
	BackgroundStartedAtMs int64
	BackgroundCount       int
}

// TimelineLiveStatus is the deterministic Layer 1 projection consumed by both
// Desktop and Mobile bottom timeline live-status bars.
type TimelineLiveStatus struct {
	Active              bool                            `json:"active"`
	Phase               TimelineLivePhase               `json:"phase,omitempty"`
	ActivityCategory    ActivityCategory                `json:"activity_category,omitempty"`
	ActivityKind        string                          `json:"activity_kind,omitempty"`
	ActivityName        string                          `json:"activity_name,omitempty"`
	Detail              string                          `json:"detail,omitempty"`
	ActiveCount         int                             `json:"active_count,omitempty"`
	BackgroundKind      protocol.BackgroundActivityKind `json:"background_kind,omitempty"`
	BackgroundSubagents int                             `json:"background_subagents,omitempty"`
	BackgroundTools     int                             `json:"background_tools,omitempty"`
	StartedAtMs         int64                           `json:"started_at_ms,omitempty"`
}

// IsScanActivityToken reports whether a tool/activity kind or name represents
// a read/search/browse/inspection operation suitable for the scan radar phase.
func IsScanActivityToken(raw string) bool {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return false
	}
	switch s {
	case "read", "search", "web_search", "fetch", "grep", "ripgrep", "glob", "find",
		"list", "ls", "view_file", "web", "browse", "inspect", "view", "scan", "query", "lookup":
		return true
	}
	if strings.HasPrefix(s, "view_file") || strings.Contains(s, "web_search") {
		return true
	}
	tokens := strings.FieldsFunc(s, func(r rune) bool {
		return !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'))
	})
	for _, tok := range tokens {
		switch tok {
		case "read", "search", "fetch", "grep", "ripgrep", "glob", "find",
			"list", "ls", "web", "browse", "inspect", "view", "scan", "query", "lookup":
			return true
		}
	}
	return false
}

// NormalizeLiveStatusDetail collapses whitespace into a single line and caps
// the rune length with an ellipsis for compact bottom-row display.
func NormalizeLiveStatusDetail(raw string, maxRunes int) string {
	fields := strings.Fields(strings.TrimSpace(raw))
	if len(fields) == 0 {
		return ""
	}
	s := strings.Join(fields, " ")
	if maxRunes <= 0 {
		maxRunes = defaultLiveStatusDetailMaxRunes
	}
	if utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	var b strings.Builder
	b.Grow(maxRunes * 3)
	n := 0
	for _, r := range s {
		if n >= maxRunes-1 {
			break
		}
		b.WriteRune(r)
		n++
	}
	b.WriteRune('…')
	return b.String()
}

// ResolveTimelineLiveStatus computes the canonical bottom live status for an
// unfinished session turn with strict deterministic priority:
//  1. Terminal / archived sessions stay inactive (unless a draft session is starting).
//  2. Waiting for user answer / approval (turn paused on human input, not finished).
//  3. Starting a new session.
//  4. Non-running sessions stay inactive (zero residual animation once complete).
//  5. Active command / edit / subagent / scan / tool activity (or ActiveTool fallback).
//  6. Active thinking vs live streaming reply text (disambiguated by seq when both exist).
//  7. Generic active working fallback so an unfinished turn is never silent at the bottom.
func ResolveTimelineLiveStatus(in TimelineLiveStatusInput) TimelineLiveStatus {
	if in.IsStartingSession {
		return TimelineLiveStatus{
			Active: true,
			Phase:  TimelineLivePhaseStarting,
		}
	}
	if in.Archived {
		return TimelineLiveStatus{}
	}
	switch in.SessionStatus {
	case protocol.SessionError, protocol.SessionStopped:
		return TimelineLiveStatus{}
	}

	if in.HasPendingApproval || in.SessionStatus == protocol.SessionWaitingApproval {
		phase := TimelineLivePhaseWaitingApproval
		if in.IsQuestionApproval {
			phase = TimelineLivePhaseWaitingQuestion
		}
		return TimelineLiveStatus{
			Active: true,
			Phase:  phase,
		}
	}

	if !in.IsRunning {
		bgTotal := in.BackgroundCount
		if bgTotal <= 0 {
			bgTotal = max(0, in.BackgroundSubagents) + max(0, in.BackgroundTools)
		}
		if bgTotal > 0 {
			bgKind := in.BackgroundKind
			if bgKind == "" {
				if in.BackgroundSubagents > 0 {
					bgKind = protocol.BackgroundActivitySubagent
				} else {
					bgKind = protocol.BackgroundActivityCommand
				}
			}
			return TimelineLiveStatus{
				Active:              true,
				Phase:               TimelineLivePhaseWaitingBackground,
				Detail:              NormalizeLiveStatusDetail(in.BackgroundTitle, defaultLiveStatusDetailMaxRunes),
				ActiveCount:         bgTotal,
				BackgroundKind:      bgKind,
				BackgroundSubagents: max(0, in.BackgroundSubagents),
				BackgroundTools:     max(0, in.BackgroundTools),
				StartedAtMs:         max(int64(0), in.BackgroundStartedAtMs),
			}
		}
		return TimelineLiveStatus{}
	}

	fallbackTool := strings.TrimSpace(in.ActiveToolFallback)
	if in.HasActiveActivity || fallbackTool != "" {
		cat := in.ActiveActivityCat
		kind := strings.TrimSpace(in.ActiveActivityKind)
		name := strings.TrimSpace(in.ActiveActivityName)
		title := strings.TrimSpace(in.ActiveActivityTitle)
		count := in.ActiveActivityCount

		if !in.HasActiveActivity {
			name = fallbackTool
			cat = ClassifyActivityCategory("", fallbackTool)
			count = 1
		} else if cat == "" {
			cat = ClassifyActivityCategory(kind, name)
		}
		if count < 1 {
			count = 1
		}

		detail := NormalizeLiveStatusDetail(title, defaultLiveStatusDetailMaxRunes)
		if detail == "" {
			detail = NormalizeLiveStatusDetail(name, defaultLiveStatusDetailMaxRunes)
		}
		if detail == "" {
			detail = NormalizeLiveStatusDetail(fallbackTool, defaultLiveStatusDetailMaxRunes)
		}

		phase := classifyLiveActivityPhase(cat, kind, name)
		return TimelineLiveStatus{
			Active:           true,
			Phase:            phase,
			ActivityCategory: cat,
			ActivityKind:     kind,
			ActivityName:     name,
			Detail:           detail,
			ActiveCount:      count,
		}
	}

	if in.HasActiveThought && (!in.HasStreamingContent || (in.LatestThoughtSeq > 0 && in.LatestMessageSeq > 0 && in.LatestThoughtSeq > in.LatestMessageSeq)) {
		return TimelineLiveStatus{
			Active: true,
			Phase:  TimelineLivePhaseThinking,
		}
	}
	if in.HasStreamingContent {
		return TimelineLiveStatus{
			Active: true,
			Phase:  TimelineLivePhaseStreaming,
		}
	}
	if in.HasActiveThought {
		return TimelineLiveStatus{
			Active: true,
			Phase:  TimelineLivePhaseThinking,
		}
	}

	return TimelineLiveStatus{
		Active: true,
		Phase:  TimelineLivePhaseWorking,
	}
}

func classifyLiveActivityPhase(cat ActivityCategory, kind, name string) TimelineLivePhase {
	switch cat {
	case ActivityCategorySubagent:
		return TimelineLivePhaseRunningSubagent
	case ActivityCategoryCommand:
		return TimelineLivePhaseRunningCommand
	case ActivityCategoryEdit:
		return TimelineLivePhaseEditingFiles
	default:
		if IsScanActivityToken(kind) || IsScanActivityToken(name) {
			return TimelineLivePhaseSearching
		}
		return TimelineLivePhaseRunningTool
	}
}

// ResolveTimelineLiveStatusFromSnapshot derives the bottom live status directly
// from a Session and its SessionTimeline snapshot, mirroring desktop/mobile UI inputs.
func ResolveTimelineLiveStatusFromSnapshot(
	sess protocol.Session,
	tl *SessionTimeline,
	activeToolFallback string,
	hasPendingApproval bool,
	isQuestionApproval bool,
	isStartingSession bool,
) TimelineLiveStatus {
	isRunning := IsSessionEffectivelyRunning(sess, tl)
	bgSum := ResolveBackgroundActivitySummary(sess)
	bgCount := len(bgSum.Items)
	if bgCount == 0 && bgSum.Active {
		bgCount = bgSum.SubagentCount + bgSum.ToolCount
	}
	in := TimelineLiveStatusInput{
		SessionStatus:         sess.Status,
		Archived:              sess.Archived,
		IsRunning:             isRunning,
		HasPendingApproval:    hasPendingApproval,
		IsQuestionApproval:    isQuestionApproval,
		IsStartingSession:     isStartingSession,
		ActiveToolFallback:    activeToolFallback,
		BackgroundSubagents:   bgSum.SubagentCount,
		BackgroundTools:       bgSum.ToolCount,
		BackgroundKind:        bgSum.PrimaryKind,
		BackgroundTitle:       bgSum.PrimaryTitle,
		BackgroundStartedAtMs: bgSum.EarliestStartedAtMs,
		BackgroundCount:       bgCount,
	}
	if tl != nil && !tl.TimelineIncomplete {
		latestTurn := resolveLatestTimelineTurn(tl)
		isInCurrentTurn := func(turnID string, seq uint64) bool {
			tid := strings.TrimSpace(turnID)
			if tid != "" {
				if ts, ok := tl.Turns[tid]; ok && ts.Completed {
					return false
				}
				if latestTurn.turnID != "" && tid != latestTurn.turnID {
					return false
				}
				return true
			}
			if seq > 0 {
				if latestTurn.minSeq > 0 && seq < latestTurn.minSeq {
					return false
				}
				if latestTurn.turnID != "" &&
					tl.Turns[latestTurn.turnID].Completed &&
					latestTurn.maxSeq > 0 &&
					seq <= latestTurn.maxSeq {
					return false
				}
			}
			return true
		}

		var sum ActivitySummary
		switch {
		case tl.ActivitySummary != nil && (len(tl.ActivitySummary.Items) > 0 || (len(tl.ToolCalls) == 0 && len(tl.WorkLog) == 0)):
			sum = *tl.ActivitySummary
		case len(tl.ToolCalls) > 0 || len(tl.WorkLog) > 0:
			sum = SummarizeActivity(tl.ToolCalls, tl.WorkLog)
		}
		if sum.ActiveCount > 0 || len(sum.Items) > 0 {
			var dominant ActivityItem
			found := false
			var latestSubagent ActivityItem
			hasSubagent := false
			activeCount := 0
			for i := len(sum.Items) - 1; i >= 0; i-- {
				it := sum.Items[i]
				if !it.Active {
					continue
				}
				if it.Collab != nil && it.Collab.Kind == CollabKindFollowUp && it.Collab.LinkedItemID != "" {
					continue
				}
				if !isInCurrentTurn(it.TurnID, it.Seq) {
					continue
				}
				activeCount++
				if it.Category != ActivityCategorySubagent {
					if !found {
						dominant = it
						found = true
					}
					continue
				}
				if !hasSubagent {
					latestSubagent = it
					hasSubagent = true
				}
			}
			if !found && hasSubagent {
				dominant = latestSubagent
				found = true
			}
			if found {
				in.HasActiveActivity = true
				in.ActiveActivityCat = dominant.Category
				in.ActiveActivityKind = dominant.Kind
				in.ActiveActivityName = dominant.Name
				in.ActiveActivityTitle = dominant.Title
				in.ActiveActivityCount = activeCount
			}
		}
		for i := len(tl.Thoughts) - 1; i >= 0; i-- {
			tb := tl.Thoughts[i]
			if tb.Completed {
				continue
			}
			tbSeq := max(tb.Seq, tb.LastSeq)
			if !isInCurrentTurn(tb.TurnID, tbSeq) {
				continue
			}
			in.HasActiveThought = true
			if tbSeq > in.LatestThoughtSeq {
				in.LatestThoughtSeq = tbSeq
			}
		}
		for i := len(tl.Messages) - 1; i >= 0; i-- {
			msg := tl.Messages[i]
			if msg.Role == protocol.RoleAssistant && msg.Streaming && strings.TrimSpace(msg.Content) != "" {
				msgSeq := max(msg.Seq, msg.LastSeq)
				if !isInCurrentTurn(msg.TurnID, msgSeq) {
					continue
				}
				in.HasStreamingContent = true
				if msgSeq > in.LatestMessageSeq {
					in.LatestMessageSeq = msgSeq
				}
				break
			}
		}
	}
	return ResolveTimelineLiveStatus(in)
}
