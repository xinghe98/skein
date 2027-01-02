package client

import (
	"sort"
	"strings"
	"time"

	"github.com/xinghe98/skein/pkg/protocol"
)

// SidebarGroupMode defines the canonical 5-mode session classification
// modes shared across desktop and mobile clients. Host scoping is elevated
// above grouping as a top-level selector and host-partitioned project layer.
type SidebarGroupMode string

const (
	SidebarGroupProjects  SidebarGroupMode = "projects"  // Default: collapsible project groups (partitioned by host when multi-host)
	SidebarGroupAttention SidebarGroupMode = "attention" // Attention Inbox (active + Working/Settled shelves)
	SidebarGroupStatus    SidebarGroupMode = "status"    // Needs You / Working / Settled buckets
	// SidebarGroupHost is a deprecated legacy value kept only for config/command
	// backward compatibility; NormalizeSidebarGroupMode upgrades it to SidebarGroupProjects.
	SidebarGroupHost    SidebarGroupMode = "host"
	SidebarGroupHarness SidebarGroupMode = "harness" // Grouped by agent provider / harness
	SidebarGroupRecent  SidebarGroupMode = "recent"  // Flat chronological list
)

// SidebarSortOrder controls global ordering across hosts, workspaces (projects),
// and sessions inside sidebar groups and flat lists (updated_at vs created_at vs manual).
type SidebarSortOrder string

const (
	SidebarSortUpdated SidebarSortOrder = "updated" // Default: global recent activity (UpdatedAt desc)
	SidebarSortCreated SidebarSortOrder = "created" // Global creation order (CreatedAt desc)
	SidebarSortManual  SidebarSortOrder = "manual"  // Manual host order (local-first alpha) & project sort_order
)

// AllSidebarGroupModes returns all user-selectable classification modes in canonical display order.
// Host is elevated above grouping and intentionally excluded as a peer mode.
func AllSidebarGroupModes() []SidebarGroupMode {
	return []SidebarGroupMode{
		SidebarGroupProjects,
		SidebarGroupAttention,
		SidebarGroupStatus,
		SidebarGroupHarness,
		SidebarGroupRecent,
	}
}

// AllSidebarSortOrders returns all supported sort orders in canonical display order.
func AllSidebarSortOrders() []SidebarSortOrder {
	return []SidebarSortOrder{
		SidebarSortUpdated,
		SidebarSortCreated,
		SidebarSortManual,
	}
}

// IsValidSidebarGroupMode reports whether raw is a recognized classification mode
// (including the legacy "host" alias so existing config.toml files load cleanly).
func IsValidSidebarGroupMode(raw string) bool {
	switch SidebarGroupMode(strings.ToLower(strings.TrimSpace(raw))) {
	case SidebarGroupProjects,
		SidebarGroupAttention,
		SidebarGroupStatus,
		SidebarGroupHost,
		SidebarGroupHarness,
		SidebarGroupRecent:
		return true
	default:
		return false
	}
}

// NormalizeSidebarGroupMode returns a canonical SidebarGroupMode, upgrading the
// deprecated peer "host" mode to "projects" (where host sits at the top layer).
func NormalizeSidebarGroupMode(raw string) SidebarGroupMode {
	mode := SidebarGroupMode(strings.ToLower(strings.TrimSpace(raw)))
	if mode == SidebarGroupHost {
		return SidebarGroupProjects
	}
	if IsValidSidebarGroupMode(string(mode)) {
		return mode
	}
	return SidebarGroupProjects
}

// NextSidebarGroupMode cycles cleanly across all classification modes.
func NextSidebarGroupMode(current string) SidebarGroupMode {
	cur := NormalizeSidebarGroupMode(current)
	all := AllSidebarGroupModes()
	for i, m := range all {
		if m == cur {
			return all[(i+1)%len(all)]
		}
	}
	return SidebarGroupProjects
}

// IsValidSidebarSortOrder reports whether raw is a recognized sort order.
func IsValidSidebarSortOrder(raw string) bool {
	switch SidebarSortOrder(strings.ToLower(strings.TrimSpace(raw))) {
	case SidebarSortUpdated, SidebarSortCreated, SidebarSortManual:
		return true
	default:
		return false
	}
}

// NormalizeSidebarSortOrder returns a valid SidebarSortOrder, defaulting to updated.
func NormalizeSidebarSortOrder(raw string) SidebarSortOrder {
	order := SidebarSortOrder(strings.ToLower(strings.TrimSpace(raw)))
	if IsValidSidebarSortOrder(string(order)) {
		return order
	}
	return SidebarSortUpdated
}

// IsSessionEffectivelyRunning reports whether sess should be presented as actively
// working across desktop and mobile session cards, status dots, filters, and composers.
// Archived, waiting-approval, errored, and stopped sessions never report as running;
// otherwise either authoritative SessionRunning or a complete timeline containing an
// in-flight streaming message / uncompleted thought block qualifies as running.
func IsSessionEffectivelyRunning(sess protocol.Session, tl *SessionTimeline) bool {
	if sess.Archived {
		return false
	}
	switch sess.Status {
	case protocol.SessionWaitingApproval, protocol.SessionError, protocol.SessionStopped:
		return false
	case protocol.SessionRunning:
		return true
	}
	if tl == nil || tl.TimelineIncomplete {
		return false
	}
	for i := len(tl.Messages) - 1; i >= 0; i-- {
		if tl.Messages[i].Streaming {
			return true
		}
	}
	for i := len(tl.Thoughts) - 1; i >= 0; i-- {
		if !tl.Thoughts[i].Completed {
			return true
		}
	}
	return false
}

// SessionStatusBucket classifies a session into the three canonical attention/status tiers:
// "needs_you", "working", or "settled".
func SessionStatusBucket(status protocol.SessionStatus, hasPendingApproval bool) string {
	if hasPendingApproval || status == protocol.SessionWaitingApproval || status == protocol.SessionError {
		return "needs_you"
	}
	if status == protocol.SessionRunning {
		return "working"
	}
	return "settled"
}

// SessionCardStatusDot identifies the semantic left-edge status dot rendered on a
// sidebar session card across desktop and mobile clients.
type SessionCardStatusDot string

const (
	SessionCardDotNone            SessionCardStatusDot = ""
	SessionCardDotNeedsInput      SessionCardStatusDot = "needs_input"
	SessionCardDotWorking         SessionCardStatusDot = "working"
	SessionCardDotCompletedUnread SessionCardStatusDot = "completed_unread"
)

// ResolveSessionCardStatusDot resolves the left status dot for a session card
// using deterministic cross-platform priority:
//  1. Needs input (pending approval / question / waiting_approval)
//  2. Working (actively running / streaming)
//  3. Completed unread (unread settled session; never mislabels errored sessions)
//  4. None (completed & read or archived cards stay unchanged with no left dot)
func ResolveSessionCardStatusDot(
	status protocol.SessionStatus,
	isRunning bool,
	hasPendingApproval bool,
	unread bool,
	archived bool,
) SessionCardStatusDot {
	if archived {
		return SessionCardDotNone
	}
	if hasPendingApproval || status == protocol.SessionWaitingApproval {
		return SessionCardDotNeedsInput
	}
	if isRunning || status == protocol.SessionRunning {
		return SessionCardDotWorking
	}
	if unread && status != protocol.SessionError {
		return SessionCardDotCompletedUnread
	}
	return SessionCardDotNone
}

// SessionCardMascotMotion selects how the animated sidebar mascot moves on an
// active (WORKING / NEEDS_INPUT) session card across desktop and mobile clients.
type SessionCardMascotMotion string

const (
	// SessionCardMascotMotionNone renders no mascot (completed / idle cards).
	SessionCardMascotMotionNone SessionCardMascotMotion = ""
	// SessionCardMascotMotionTyping keeps the character's head and body still and
	// only cycles the typing hands: the agent is streaming a reply or reasoning.
	SessionCardMascotMotionTyping SessionCardMascotMotion = "typing"
	// SessionCardMascotMotionBounce plays the full-body bouncing sprite with a
	// vertical micro-bob: the agent is executing commands / tools, or the card
	// needs user input (needs-input sprite).
	SessionCardMascotMotionBounce SessionCardMascotMotion = "bounce"
)

// ResolveSessionCardMascotMotion resolves the mascot motion for a session card:
//   - NEEDS_INPUT -> bounce (unchanged waving needs-input sprite)
//   - WORKING with an in-flight tool / command -> bounce
//   - WORKING without in-flight tools (plain reply streaming / reasoning) -> typing
//   - anything else -> none
func ResolveSessionCardMascotMotion(dot SessionCardStatusDot, toolActive bool) SessionCardMascotMotion {
	switch dot {
	case SessionCardDotNeedsInput:
		return SessionCardMascotMotionBounce
	case SessionCardDotWorking:
		if toolActive {
			return SessionCardMascotMotionBounce
		}
		return SessionCardMascotMotionTyping
	default:
		return SessionCardMascotMotionNone
	}
}

// SessionCardToolActive reports whether a session card should read as "executing
// commands / tools" rather than "replying":
//   - timelineToolActive: the locally projected timeline has an in-flight tool /
//     work-log step (see SessionTimelineHasOpenToolStep);
//   - presenceActiveTool: the daemon's live peer presence ActiveTool, which also
//     covers sessions whose timeline is not hydrated on this client;
//   - a card that is only WORKING because of delegated child subagents (the
//     session itself is not running) counts as tool work as well.
func SessionCardToolActive(timelineToolActive bool, presenceActiveTool string, selfRunning bool, activeSubagentCount int) bool {
	if timelineToolActive || strings.TrimSpace(presenceActiveTool) != "" {
		return true
	}
	return !selfRunning && activeSubagentCount > 0
}

// SessionTimelineHasOpenToolStep reports whether tl has a tool call or work-log
// step in flight. Only steps on not-yet-completed turns count, so stale
// unterminated tools from earlier turns never pin the mascot into the tool
// animation. Entries are scanned newest-first and the scan stops at the first
// entry of a completed turn (older entries are settled history), keeping the
// cost proportional to the live tail.
func SessionTimelineHasOpenToolStep(tl *SessionTimeline) bool {
	if tl == nil {
		return false
	}
	turnState := func(turnID string) (open, completed bool) {
		tid := strings.TrimSpace(turnID)
		if tid == "" {
			return false, false
		}
		s, ok := tl.Turns[tid]
		if !ok {
			return false, false
		}
		return !s.Completed, s.Completed
	}
	for i := len(tl.ToolCalls) - 1; i >= 0; i-- {
		tc := tl.ToolCalls[i]
		open, completed := turnState(tc.TurnID)
		if completed {
			break
		}
		if toolStepInFlight(tc.Status, open) {
			return true
		}
	}
	for i := len(tl.WorkLog) - 1; i >= 0; i-- {
		wl := tl.WorkLog[i]
		open, completed := turnState(wl.TurnID)
		if completed {
			break
		}
		if toolStepInFlight(wl.Status, open) {
			return true
		}
	}
	return false
}

// toolStepInFlight reports whether a tool/work-log status is live. An empty
// status only counts when the step is anchored to a known open turn, so legacy
// entries without status or turn metadata never read as in flight.
func toolStepInFlight(status string, openTurn bool) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "running", "pending", "in_progress":
		return true
	case "":
		return openTurn
	default:
		return false
	}
}

// SidebarTrailingKind identifies the semantic right-edge status indicator rendered
// on a sidebar session row across Desktop and Mobile clients.
type SidebarTrailingKind string

const (
	SidebarTrailingNone             SidebarTrailingKind = ""
	SidebarTrailingApproval         SidebarTrailingKind = "approval"
	SidebarTrailingApprovalQuestion SidebarTrailingKind = "approval_question"
	SidebarTrailingError            SidebarTrailingKind = "error"
	SidebarTrailingWorking          SidebarTrailingKind = "working"
	SidebarTrailingSubagentWorking  SidebarTrailingKind = "subagent_working"
	SidebarTrailingSleeping         SidebarTrailingKind = "sleeping"
	SidebarTrailingUnreadDone       SidebarTrailingKind = "unread_done"
	SidebarTrailingCompletedAge     SidebarTrailingKind = "completed_age"
)

// ResolveSessionTrailingKind resolves the right-edge indicator for a session card
// using deterministic cross-platform priority:
//  1. Archived -> none
//  2. Pending approval on self -> circular "?" in StatusPlan (question) or StatusApproval (approval)
//  3. Active child subagent awaiting approval -> circular "?" in StatusApproval
//  4. Errored -> error badge
//  5. Actively running -> working indicator
//  6. Active child subagent running -> subagent working indicator
//  7. Stopped/sleeping -> sleeping indicator
//  8. Completed & unread -> circular "✓" in StatusDone (unchanged)
//  9. Completed & read (no pending action) -> elapsed time since last completion (no icon)
func ResolveSessionTrailingKind(
	status protocol.SessionStatus,
	isRunning bool,
	hasPendingApproval bool,
	isQuestionApproval bool,
	subagentNeedsApproval bool,
	activeSubagentCount int,
	unread bool,
	archived bool,
) SidebarTrailingKind {
	if archived {
		return SidebarTrailingNone
	}
	if hasPendingApproval || status == protocol.SessionWaitingApproval {
		if isQuestionApproval {
			return SidebarTrailingApprovalQuestion
		}
		return SidebarTrailingApproval
	}
	if subagentNeedsApproval {
		return SidebarTrailingApproval
	}
	if status == protocol.SessionError {
		return SidebarTrailingError
	}
	if isRunning || status == protocol.SessionRunning {
		return SidebarTrailingWorking
	}
	if activeSubagentCount > 0 {
		return SidebarTrailingSubagentWorking
	}
	if status == protocol.SessionStopped {
		return SidebarTrailingSleeping
	}
	if unread {
		return SidebarTrailingUnreadDone
	}
	return SidebarTrailingCompletedAge
}

// EffectiveSessionCompletedAt returns the authoritative timestamp of a session's
// last completed turn (LastCompletedAt), falling back cleanly to UpdatedAt then
// CreatedAt for legacy daemons or brand-new sessions that have not completed a turn yet.
func EffectiveSessionCompletedAt(lastCompletedAt *time.Time, updatedAt, createdAt time.Time) time.Time {
	if lastCompletedAt != nil && !lastCompletedAt.IsZero() {
		return lastCompletedAt.UTC()
	}
	if !updatedAt.IsZero() {
		return updatedAt.UTC()
	}
	if !createdAt.IsZero() {
		return createdAt.UTC()
	}
	return time.Time{}
}

// EffectiveSessionWaitingSince returns the authoritative start timestamp of a
// session's current unresolved attention wait:
//  1. Earliest non-zero ApprovalRequest.CreatedAt among approvals;
//  2. Else earliest non-zero UpdatedAtMs (falling back to StartedAtMs) among
//     childSubagents with WaitingApproval;
//  3. Else sess.UpdatedAt;
//  4. Else sess.CreatedAt.
func EffectiveSessionWaitingSince(
	sess protocol.Session,
	approvals []protocol.ApprovalRequest,
	childSubagents []ActiveSubagentItem,
) time.Time {
	var earliest time.Time
	for _, req := range approvals {
		if req.CreatedAt.IsZero() {
			continue
		}
		ts := req.CreatedAt.UTC()
		if earliest.IsZero() || ts.Before(earliest) {
			earliest = ts
		}
	}
	if !earliest.IsZero() {
		return earliest
	}

	var earliestSubMs int64
	for _, sub := range childSubagents {
		if !sub.WaitingApproval {
			continue
		}
		ms := sub.UpdatedAtMs
		if ms <= 0 {
			ms = sub.StartedAtMs
		}
		if ms <= 0 {
			continue
		}
		if earliestSubMs == 0 || ms < earliestSubMs {
			earliestSubMs = ms
		}
	}
	if earliestSubMs > 0 {
		return time.UnixMilli(earliestSubMs).UTC()
	}

	if !sess.UpdatedAt.IsZero() {
		return sess.UpdatedAt.UTC()
	}
	if !sess.CreatedAt.IsZero() {
		return sess.CreatedAt.UTC()
	}
	return time.Time{}
}

// EffectiveSessionWorkingSince returns the authoritative start timestamp of a
// session's current active work:
//  1. Active turn StartedAt in tl.Turns (latest uncompleted turn with non-zero
//     StartedAt), or else earliest active ToolCallState.Timestamp in tl.ToolCalls;
//  2. Else earliest non-zero StartedAtMs among running (non-approval-waiting)
//     childSubagents;
//  3. Else sess.UpdatedAt;
//  4. Else sess.CreatedAt.
func EffectiveSessionWorkingSince(
	sess protocol.Session,
	tl *SessionTimeline,
	childSubagents []ActiveSubagentItem,
) time.Time {
	if tl != nil && (!tl.TimelineIncomplete || sess.Status == protocol.SessionRunning) {
		var activeTurnStart time.Time
		for _, turn := range tl.Turns {
			if turn.Completed || turn.StartedAt.IsZero() {
				continue
			}
			ts := turn.StartedAt.UTC()
			if activeTurnStart.IsZero() || ts.After(activeTurnStart) {
				activeTurnStart = ts
			}
		}
		if !activeTurnStart.IsZero() {
			return activeTurnStart
		}

		var earliestTool time.Time
		for _, tc := range tl.ToolCalls {
			if !IsToolCallActive(tc.Status) || tc.Timestamp.IsZero() {
				continue
			}
			ts := tc.Timestamp.UTC()
			if earliestTool.IsZero() || ts.Before(earliestTool) {
				earliestTool = ts
			}
		}
		if !earliestTool.IsZero() {
			return earliestTool
		}
	}

	var earliestSubStartMs int64
	for _, sub := range childSubagents {
		if sub.WaitingApproval || sub.StartedAtMs <= 0 {
			continue
		}
		if earliestSubStartMs == 0 || sub.StartedAtMs < earliestSubStartMs {
			earliestSubStartMs = sub.StartedAtMs
		}
	}
	if earliestSubStartMs > 0 {
		return time.UnixMilli(earliestSubStartMs).UTC()
	}

	if !sess.UpdatedAt.IsZero() {
		return sess.UpdatedAt.UTC()
	}
	if !sess.CreatedAt.IsZero() {
		return sess.CreatedAt.UTC()
	}
	return time.Time{}
}

// RelativeAgeUnit identifies the canonical display bucket for elapsed time since
// a session's last completion across Desktop and Mobile clients.
type RelativeAgeUnit string

const (
	RelativeAgeNone    RelativeAgeUnit = ""
	RelativeAgeJustNow RelativeAgeUnit = "now"
	RelativeAgeSeconds RelativeAgeUnit = "s"
	RelativeAgeMinutes RelativeAgeUnit = "m"
	RelativeAgeHours   RelativeAgeUnit = "h"
	RelativeAgeDays    RelativeAgeUnit = "d"
)

// RelativeAgeBucket holds a canonical elapsed-time decomposition (Unit + Count)
// shared across Desktop and Mobile displays.
type RelativeAgeBucket struct {
	Unit  RelativeAgeUnit `json:"unit"`
	Count int             `json:"count"`
}

// ComputeRelativeAgeBucket decomposes (now - ts) into a deterministic bucket shared
// by Desktop and Mobile:
//   - ts.IsZero(): ("", 0)
//   - elapsed < 1s (including remote clock skew): ("now", 0)
//   - 1s <= elapsed < 60s: ("s", seconds)
//   - 1m <= elapsed < 60m: ("m", minutes)
//   - 1h <= elapsed < 24h: ("h", hours)
//   - elapsed >= 24h:      ("d", days)
func ComputeRelativeAgeBucket(ts, now time.Time) (RelativeAgeUnit, int) {
	if ts.IsZero() {
		return RelativeAgeNone, 0
	}
	d := now.Sub(ts)
	if d < time.Second {
		return RelativeAgeJustNow, 0
	}
	secs := int(d / time.Second)
	if secs < 60 {
		return RelativeAgeSeconds, secs
	}
	mins := secs / 60
	if mins < 60 {
		return RelativeAgeMinutes, mins
	}
	hours := mins / 60
	if hours < 24 {
		return RelativeAgeHours, hours
	}
	days := hours / 24
	return RelativeAgeDays, days
}

// ComputeElapsedDurationBucket decomposes (now - ts) into a deterministic
// elapsed-duration bucket for active waiting/running display (same bucket units
// as ComputeRelativeAgeBucket, intended to be formatted without "ago", e.g.
// "4m", "12s", "2h", "1d"). Negative durations (clock skew) clamp to RelativeAgeJustNow.
func ComputeElapsedDurationBucket(ts, now time.Time) RelativeAgeBucket {
	unit, count := ComputeRelativeAgeBucket(ts, now)
	return RelativeAgeBucket{Unit: unit, Count: count}
}

// SidebarGroupKindPinned is the canonical SidebarGroup.Kind / Key for the top-most
// pinned sessions section prepended across grouped sidebar modes.
const SidebarGroupKindPinned = "pinned"

// SidebarGroup represents one collapsible or flat group of sessions returned by GroupSessions.
type SidebarGroup struct {
	Key        string               `json:"key"`
	Kind       string               `json:"kind"` // "pinned" | "project" | "attention" | "status" | "host" | "harness" | "recent"
	Label      string               `json:"label"`
	Subtitle   string               `json:"subtitle,omitempty"`
	ProjectID  string               `json:"project_id,omitempty"`
	HostID     string               `json:"host_id,omitempty"`
	Harness    protocol.HarnessKind `json:"harness,omitempty"`
	SessionIDs []string             `json:"session_ids"`
	TotalCount int                  `json:"total_count"`
}

// EffectiveLastTurnHarness returns the harness that executed the session's last
// turn (sess.LastTurnHarness) when recorded, falling back to sess.Harness.
func EffectiveLastTurnHarness(sess protocol.Session) protocol.HarnessKind {
	if h := protocol.HarnessKind(strings.TrimSpace(string(sess.LastTurnHarness))); h != "" {
		return h
	}
	return protocol.HarnessKind(strings.TrimSpace(string(sess.Harness)))
}

// CanonicalHarnessKind normalizes harness aliases via protocol.NormalizeHarnessKind
// (e.g. "antigravity" -> "agy", "factory" -> "droid") for consistent cross-platform deduplication.
func CanonicalHarnessKind(raw protocol.HarnessKind) protocol.HarnessKind {
	return protocol.NormalizeHarnessKind(string(raw))
}

// MergeUsedHarnesses returns a deduplicated slice of canonical harnesses
// preserving first-seen order across base and add.
func MergeUsedHarnesses(base []protocol.HarnessKind, add ...protocol.HarnessKind) []protocol.HarnessKind {
	total := len(base) + len(add)
	if total == 0 {
		return nil
	}
	seen := make(map[protocol.HarnessKind]struct{}, total)
	out := make([]protocol.HarnessKind, 0, total)
	appendOne := func(h protocol.HarnessKind) {
		ch := CanonicalHarnessKind(h)
		if ch == "" {
			return
		}
		if _, ok := seen[ch]; ok {
			return
		}
		seen[ch] = struct{}{}
		out = append(out, ch)
	}
	for _, h := range base {
		appendOne(h)
	}
	for _, h := range add {
		appendOne(h)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// SessionDisplayHarnesses returns the ordered, deduplicated list of harnesses
// to render as left-stacked icons on a session row:
//   - Index 0 is ALWAYS the main session's harness (EffectiveLastTurnHarness(sess)).
//   - Subsequent entries are any other distinct harnesses used in the session's
//     prior turns or spawned subagents (sess.UsedHarnesses + extraHarnesses).
func SessionDisplayHarnesses(sess protocol.Session, extraHarnesses ...protocol.HarnessKind) []protocol.HarnessKind {
	primary := CanonicalHarnessKind(EffectiveLastTurnHarness(sess))
	var out []protocol.HarnessKind
	if primary != "" {
		out = append(out, primary)
	}
	out = MergeUsedHarnesses(out, sess.UsedHarnesses...)
	out = MergeUsedHarnesses(out, extraHarnesses...)
	return out
}

// GroupSessions classifies and sorts projected sessions from snap according to
// mode, sortOrder, and optional case-insensitive substring query.
func GroupSessions(snap StateSnapshot, mode SidebarGroupMode, sortOrder SidebarSortOrder, query string) []SidebarGroup {
	mode = NormalizeSidebarGroupMode(string(mode))
	sortOrder = NormalizeSidebarSortOrder(string(sortOrder))
	q := strings.ToLower(strings.TrimSpace(query))

	projectByID := make(map[string]protocol.Project, len(snap.Projects))
	for _, p := range snap.Projects {
		projectByID[p.ID] = p
	}
	hostByID := make(map[string]HostState, len(snap.Hosts))
	for _, hs := range snap.Hosts {
		hostByID[hs.Host.ID] = hs
	}

	sessions := make([]protocol.Session, 0, len(snap.Sessions))
	allVisibleSessions := make([]protocol.Session, 0, len(snap.Sessions))
	for mapKey, sess := range snap.Sessions {
		if strings.TrimSpace(sess.ID) == "" {
			sess.ID = strings.TrimSpace(mapKey)
		}
		if strings.TrimSpace(sess.ID) == "" {
			continue
		}
		if sess.Ephemeral {
			continue
		}
		if !sess.Archived {
			allVisibleSessions = append(allVisibleSessions, sess)
		}
		if q != "" && !sessionMatchesSidebarQuery(sess, projectByID[sess.ProjectID], hostByID[sess.HostID], q) {
			continue
		}
		sessions = append(sessions, sess)
	}
	sortSessionsForSidebar(sessions, sortOrder)
	sessions = dedupSessionsByID(sessions)

	switch mode {
	case SidebarGroupProjects:
		pinned, unpinned := splitPinnedSessions(sessions)
		return prependPinnedGroup(pinned, groupSessionsByProject(snap, unpinned, allVisibleSessions, projectByID, hostByID, q, sortOrder))
	case SidebarGroupAttention:
		return groupSessionsForAttention(snap, sessions)
	case SidebarGroupStatus:
		pinned, unpinned := splitPinnedSessions(sessions)
		return prependPinnedGroup(pinned, groupSessionsByStatus(snap, unpinned))
	case SidebarGroupHost:
		pinned, unpinned := splitPinnedSessions(sessions)
		return prependPinnedGroup(pinned, groupSessionsByHost(unpinned, hostByID))
	case SidebarGroupHarness:
		pinned, unpinned := splitPinnedSessions(sessions)
		return prependPinnedGroup(pinned, groupSessionsByHarness(unpinned))
	case SidebarGroupRecent:
		ids := extractSessionIDs(OrderSessionsWithChildren(sessions))
		if len(ids) == 0 {
			return []SidebarGroup{}
		}
		return []SidebarGroup{{
			Key:        "recent",
			Kind:       "recent",
			Label:      "recent",
			SessionIDs: ids,
			TotalCount: len(ids),
		}}
	default:
		pinned, unpinned := splitPinnedSessions(sessions)
		return prependPinnedGroup(pinned, groupSessionsByProject(snap, unpinned, allVisibleSessions, projectByID, hostByID, q, sortOrder))
	}
}

func splitPinnedSessions(sessions []protocol.Session) (pinned, unpinned []protocol.Session) {
	for _, sess := range sessions {
		if sess.Pinned && !sess.Archived {
			pinned = append(pinned, sess)
		} else {
			unpinned = append(unpinned, sess)
		}
	}
	return pinned, unpinned
}

func prependPinnedGroup(pinned []protocol.Session, groups []SidebarGroup) []SidebarGroup {
	if len(pinned) == 0 {
		return groups
	}
	ids := extractSessionIDs(OrderSessionsWithChildren(pinned))
	out := make([]SidebarGroup, 0, len(groups)+1)
	out = append(out, SidebarGroup{
		Key:        SidebarGroupKindPinned,
		Kind:       SidebarGroupKindPinned,
		Label:      SidebarGroupKindPinned,
		SessionIDs: ids,
		TotalCount: len(ids),
	})
	out = append(out, groups...)
	return out
}

func groupSessionsByProject(
	snap StateSnapshot,
	sessions []protocol.Session,
	allVisibleSessions []protocol.Session,
	projectByID map[string]protocol.Project,
	hostByID map[string]HostState,
	query string,
	sortOrder SidebarSortOrder,
) []SidebarGroup {
	byProj := make(map[string][]protocol.Session)
	for _, sess := range sessions {
		pid := strings.TrimSpace(sess.ProjectID)
		if pid == "" {
			pid = "unassigned"
		}
		byProj[pid] = append(byProj[pid], sess)
	}

	orderedProjects := make([]protocol.Project, len(snap.Projects))
	copy(orderedProjects, snap.Projects)
	if NormalizeSidebarSortOrder(string(sortOrder)) == SidebarSortManual {
		SortProjectsByManualOrderStable(orderedProjects)
	}

	type projectGroupCandidate struct {
		group     SidebarGroup
		sortOrder int
		effTS     time.Time
	}

	maxSessionTS := make(map[string]time.Time)
	if NormalizeSidebarSortOrder(string(sortOrder)) != SidebarSortManual {
		for _, sess := range allVisibleSessions {
			if sess.Ephemeral || sess.Archived {
				continue
			}
			pid := strings.TrimSpace(sess.ProjectID)
			if pid == "" {
				pid = "unassigned"
			}
			ts := SessionSortTimestamp(sess, sortOrder)
			if !ts.IsZero() && (maxSessionTS[pid].IsZero() || ts.After(maxSessionTS[pid])) {
				maxSessionTS[pid] = ts
			}
		}
	}

	var candidates []projectGroupCandidate
	seen := make(map[string]bool, len(orderedProjects))
	for _, proj := range orderedProjects {
		if seen[proj.ID] {
			continue
		}
		seen[proj.ID] = true
		list := byProj[proj.ID]
		if query != "" && len(list) == 0 {
			continue
		}
		hostLabel := proj.HostID
		if hs, ok := hostByID[proj.HostID]; ok && strings.TrimSpace(hs.Host.Name) != "" {
			hostLabel = hs.Host.Name
		}
		ids := extractSessionIDs(OrderSessionsWithChildren(list))
		effTS := maxSessionTS[strings.TrimSpace(proj.ID)]
		if effTS.IsZero() {
			effTS = ProjectSortTimestamp(proj, sortOrder)
		}
		candidates = append(candidates, projectGroupCandidate{
			group: SidebarGroup{
				Key:        "project:" + proj.ID,
				Kind:       "project",
				Label:      nonEmptyString(proj.Name, proj.ID),
				Subtitle:   hostLabel,
				ProjectID:  proj.ID,
				HostID:     proj.HostID,
				SessionIDs: ids,
				TotalCount: len(ids),
			},
			sortOrder: proj.SortOrder,
			effTS:     effTS,
		})
	}

	var orphanIDs []string
	for pid := range byProj {
		if !seen[pid] {
			orphanIDs = append(orphanIDs, pid)
		}
	}
	sort.Strings(orphanIDs)
	for _, pid := range orphanIDs {
		list := byProj[pid]
		ids := extractSessionIDs(OrderSessionsWithChildren(list))
		label := pid
		var proj protocol.Project
		if p, ok := projectByID[pid]; ok {
			proj = p
			if strings.TrimSpace(p.Name) != "" {
				label = p.Name
			}
		}
		effTS := maxSessionTS[pid]
		if effTS.IsZero() {
			effTS = ProjectSortTimestamp(proj, sortOrder)
		}
		candidates = append(candidates, projectGroupCandidate{
			group: SidebarGroup{
				Key:        "project:" + pid,
				Kind:       "project",
				Label:      label,
				ProjectID:  pid,
				SessionIDs: ids,
				TotalCount: len(ids),
			},
			sortOrder: proj.SortOrder,
			effTS:     effTS,
		})
	}

	if NormalizeSidebarSortOrder(string(sortOrder)) != SidebarSortManual && len(candidates) > 1 {
		sort.SliceStable(candidates, func(i, j int) bool {
			a, b := candidates[i], candidates[j]
			if cmp := CompareTimestampsDescZeroLast(a.effTS, b.effTS); cmp != 0 {
				return cmp < 0
			}
			aManual := a.sortOrder > 0
			bManual := b.sortOrder > 0
			if aManual != bManual {
				return aManual
			}
			if aManual && a.sortOrder != b.sortOrder {
				return a.sortOrder < b.sortOrder
			}
			li := strings.ToLower(strings.TrimSpace(a.group.Label))
			lj := strings.ToLower(strings.TrimSpace(b.group.Label))
			if li != lj {
				return li < lj
			}
			return a.group.ProjectID < b.group.ProjectID
		})
	}

	if len(candidates) == 0 {
		return []SidebarGroup{}
	}
	out := make([]SidebarGroup, len(candidates))
	for i, c := range candidates {
		out[i] = c.group
	}
	return out
}

func groupSessionsForAttention(snap StateSnapshot, sessions []protocol.Session) []SidebarGroup {
	activeSubsByParent := BuildActiveSubagentsByParent(snap)
	var pinned, needsYou, working, settled []protocol.Session
	for _, sess := range sessions {
		if sess.Pinned && !sess.Archived {
			pinned = append(pinned, sess)
			continue
		}
		subRollup := RollupParentActiveSubagents(activeSubsByParent, sess.ID)
		hasAppr := len(snap.Approvals[sess.ID]) > 0 || sess.UnreadApprovals > 0 || subRollup.WaitingApproval
		effStatus := sess.Status
		if effStatus != protocol.SessionWaitingApproval && effStatus != protocol.SessionError &&
			(IsSessionEffectivelyRunning(sess, snap.Timelines[sess.ID]) || subRollup.Count > 0) {
			effStatus = protocol.SessionRunning
		}
		switch SessionStatusBucket(effStatus, hasAppr) {
		case "needs_you":
			needsYou = append(needsYou, sess)
		case "working":
			working = append(working, sess)
		default:
			settled = append(settled, sess)
		}
	}
	sortSessionsByWaitingSinceAsc(needsYou, snap, activeSubsByParent)
	sortSessionsByWorkingSinceAsc(working, snap, activeSubsByParent)
	ordered := make([]string, 0, len(sessions))
	ordered = append(ordered, extractSessionIDs(OrderSessionsWithChildren(pinned))...)
	ordered = append(ordered, extractSessionIDs(OrderSessionsWithChildren(needsYou))...)
	ordered = append(ordered, extractSessionIDs(OrderSessionsWithChildren(working))...)
	ordered = append(ordered, extractSessionIDs(OrderSessionsWithChildren(settled))...)
	if len(ordered) == 0 {
		return []SidebarGroup{}
	}
	return []SidebarGroup{{
		Key:        "attention",
		Kind:       "attention",
		Label:      "attention",
		SessionIDs: ordered,
		TotalCount: len(ordered),
	}}
}

func groupSessionsByStatus(snap StateSnapshot, sessions []protocol.Session) []SidebarGroup {
	activeSubsByParent := BuildActiveSubagentsByParent(snap)
	buckets := map[string][]protocol.Session{
		"needs_you": nil,
		"working":   nil,
		"settled":   nil,
	}
	for _, sess := range sessions {
		subRollup := RollupParentActiveSubagents(activeSubsByParent, sess.ID)
		hasAppr := len(snap.Approvals[sess.ID]) > 0 || sess.UnreadApprovals > 0 || subRollup.WaitingApproval
		effStatus := sess.Status
		if effStatus != protocol.SessionWaitingApproval && effStatus != protocol.SessionError &&
			(IsSessionEffectivelyRunning(sess, snap.Timelines[sess.ID]) || subRollup.Count > 0) {
			effStatus = protocol.SessionRunning
		}
		b := SessionStatusBucket(effStatus, hasAppr)
		buckets[b] = append(buckets[b], sess)
	}
	sortSessionsByWaitingSinceAsc(buckets["needs_you"], snap, activeSubsByParent)
	sortSessionsByWorkingSinceAsc(buckets["working"], snap, activeSubsByParent)
	order := []string{"needs_you", "working", "settled"}
	out := make([]SidebarGroup, 0, len(order))
	for _, key := range order {
		list := buckets[key]
		if len(list) == 0 {
			continue
		}
		ids := extractSessionIDs(OrderSessionsWithChildren(list))
		out = append(out, SidebarGroup{
			Key:        "status:" + key,
			Kind:       "status",
			Label:      key,
			SessionIDs: ids,
			TotalCount: len(ids),
		})
	}
	return out
}

func compareTimeAscZeroLast(a, b time.Time) int {
	aZero := a.IsZero()
	bZero := b.IsZero()
	if aZero && bZero {
		return 0
	}
	if aZero {
		return 1
	}
	if bZero {
		return -1
	}
	if a.Before(b) {
		return -1
	}
	if b.Before(a) {
		return 1
	}
	return 0
}

func sortSessionsByWaitingSinceAsc(
	list []protocol.Session,
	snap StateSnapshot,
	activeSubsByParent map[string][]ActiveSubagentItem,
) {
	if len(list) <= 1 {
		return
	}
	tsByID := make(map[string]time.Time, len(list))
	for _, sess := range list {
		tsByID[sess.ID] = EffectiveSessionWaitingSince(sess, snap.Approvals[sess.ID], activeSubsByParent[sess.ID])
	}
	sort.Slice(list, func(i, j int) bool {
		a, b := list[i], list[j]
		aPinned := a.Pinned && !a.Archived
		bPinned := b.Pinned && !b.Archived
		if aPinned != bPinned {
			return aPinned
		}
		if cmp := compareTimeAscZeroLast(tsByID[a.ID], tsByID[b.ID]); cmp != 0 {
			return cmp < 0
		}
		return a.ID < b.ID
	})
}

func sortSessionsByWorkingSinceAsc(
	list []protocol.Session,
	snap StateSnapshot,
	activeSubsByParent map[string][]ActiveSubagentItem,
) {
	if len(list) <= 1 {
		return
	}
	tsByID := make(map[string]time.Time, len(list))
	for _, sess := range list {
		tsByID[sess.ID] = EffectiveSessionWorkingSince(sess, snap.Timelines[sess.ID], activeSubsByParent[sess.ID])
	}
	sort.Slice(list, func(i, j int) bool {
		a, b := list[i], list[j]
		aPinned := a.Pinned && !a.Archived
		bPinned := b.Pinned && !b.Archived
		if aPinned != bPinned {
			return aPinned
		}
		if cmp := compareTimeAscZeroLast(tsByID[a.ID], tsByID[b.ID]); cmp != 0 {
			return cmp < 0
		}
		return a.ID < b.ID
	})
}

func groupSessionsByHost(sessions []protocol.Session, hostByID map[string]HostState) []SidebarGroup {
	byHost := make(map[string][]protocol.Session)
	var keys []string
	for _, sess := range sessions {
		hid := strings.TrimSpace(sess.HostID)
		if hid == "" {
			hid = "local"
		}
		if _, exists := byHost[hid]; !exists {
			keys = append(keys, hid)
		}
		byHost[hid] = append(byHost[hid], sess)
	}
	sort.Slice(keys, func(i, j int) bool {
		// Keep local host first when present.
		iLocal := keys[i] == "host-local" || keys[i] == "local"
		jLocal := keys[j] == "host-local" || keys[j] == "local"
		if iLocal != jLocal {
			return iLocal
		}
		return keys[i] < keys[j]
	})

	out := make([]SidebarGroup, 0, len(keys))
	for _, hid := range keys {
		list := byHost[hid]
		label := hid
		subtitle := ""
		if hs, ok := hostByID[hid]; ok {
			if strings.TrimSpace(hs.Host.Name) != "" {
				label = hs.Host.Name
			}
			subtitle = string(hs.ActiveMode)
			if subtitle == "" {
				subtitle = string(hs.Host.Mode)
			}
		}
		ids := extractSessionIDs(OrderSessionsWithChildren(list))
		out = append(out, SidebarGroup{
			Key:        "host:" + hid,
			Kind:       "host",
			Label:      label,
			Subtitle:   subtitle,
			HostID:     hid,
			SessionIDs: ids,
			TotalCount: len(ids),
		})
	}
	return out
}

func groupSessionsByHarness(sessions []protocol.Session) []SidebarGroup {
	byHarness := make(map[protocol.HarnessKind][]protocol.Session)
	for _, sess := range sessions {
		h := sess.Harness
		byHarness[h] = append(byHarness[h], sess)
	}

	canonicalOrder := protocol.CanonicalStructuredHarnesses()
	seen := make(map[protocol.HarnessKind]bool, len(canonicalOrder))
	orderedKinds := make([]protocol.HarnessKind, 0, len(byHarness))
	for _, h := range canonicalOrder {
		if len(byHarness[h]) > 0 {
			seen[h] = true
			orderedKinds = append(orderedKinds, h)
		}
	}
	var extras []string
	for h := range byHarness {
		if !seen[h] {
			extras = append(extras, string(h))
		}
	}
	sort.Strings(extras)
	for _, raw := range extras {
		orderedKinds = append(orderedKinds, protocol.HarnessKind(raw))
	}

	out := make([]SidebarGroup, 0, len(orderedKinds))
	for _, h := range orderedKinds {
		ids := extractSessionIDs(OrderSessionsWithChildren(byHarness[h]))
		key := string(h)
		if key == "" {
			key = "unknown"
		}
		out = append(out, SidebarGroup{
			Key:        "harness:" + key,
			Kind:       "harness",
			Label:      key,
			Harness:    h,
			SessionIDs: ids,
			TotalCount: len(ids),
		})
	}
	return out
}

func sortSessionsForSidebar(list []protocol.Session, order SidebarSortOrder) {
	sort.Slice(list, func(i, j int) bool {
		a, b := list[i], list[j]
		aPinned := a.Pinned && !a.Archived
		bPinned := b.Pinned && !b.Archived
		if aPinned != bPinned {
			return aPinned
		}
		var ta, tb time.Time
		if order == SidebarSortCreated {
			ta, tb = a.CreatedAt, b.CreatedAt
			if ta.IsZero() {
				ta = a.UpdatedAt
			}
			if tb.IsZero() {
				tb = b.UpdatedAt
			}
		} else {
			ta, tb = a.UpdatedAt, b.UpdatedAt
			if ta.IsZero() {
				ta = a.CreatedAt
			}
			if tb.IsZero() {
				tb = b.CreatedAt
			}
		}
		if !ta.Equal(tb) {
			return ta.After(tb)
		}
		return a.ID < b.ID
	})
}

func sessionMatchesSidebarQuery(sess protocol.Session, proj protocol.Project, hs HostState, q string) bool {
	if strings.Contains(strings.ToLower(sess.Title), q) ||
		strings.Contains(strings.ToLower(proj.Name), q) ||
		strings.Contains(strings.ToLower(string(sess.Harness)), q) ||
		strings.Contains(strings.ToLower(hs.Host.Name), q) {
		return true
	}
	if proj.IsGit() && sess.SourceContext != nil && strings.Contains(strings.ToLower(sess.SourceContext.Branch), q) {
		return true
	}
	return false
}

func dedupSessionsByID(list []protocol.Session) []protocol.Session {
	if len(list) <= 1 {
		return list
	}
	seen := make(map[string]bool, len(list))
	out := make([]protocol.Session, 0, len(list))
	for _, s := range list {
		if seen[s.ID] {
			continue
		}
		seen[s.ID] = true
		out = append(out, s)
	}
	return out
}

func extractSessionIDs(list []protocol.Session) []string {
	if len(list) == 0 {
		return []string{}
	}
	seen := make(map[string]bool, len(list))
	ids := make([]string, 0, len(list))
	for _, s := range list {
		if s.ID == "" || seen[s.ID] {
			continue
		}
		seen[s.ID] = true
		ids = append(ids, s.ID)
	}
	return ids
}

// SidebarTreeNode is a minimal identity+lineage descriptor used by
// OrderSidebarTreeIndices and BuildSidebarTreeRows so Desktop and Mobile share
// identical parent-child nesting and connector topology rules.
type SidebarTreeNode struct {
	ID              string
	ParentSessionID string
}

// SidebarTreeRowMeta describes the visual tree topology for one ordered row
// inside a sidebar group or bucket.
type SidebarTreeRowMeta struct {
	// Depth is the nesting depth within the current group (0 = root or detached child,
	// 1 = direct child of an in-group parent, 2+ = deeper descendant).
	Depth int
	// NestedUnderParent is true when Depth > 0 (parent is rendered above in the same group).
	NestedUnderParent bool
	// HasNestedChildren is true on a root row (Depth == 0) immediately followed by
	// one or more nested descendant rows in the same group.
	HasNestedChildren bool
	// OuterStemContinues is true when another root-level subtree follows this row's
	// root ancestor in the same group (so an outer group/project vertical rail continues).
	OuterStemContinues bool
	// IsLastBranch is true when this row terminates its active rail:
	// - For Depth == 0: this root (and its subtree) is the last root in the group.
	// - For Depth > 0: this row is the last nested descendant under its root parent.
	IsLastBranch bool
}

// OrderSidebarTreeIndices reorders an already-sorted slice of SidebarTreeNodes
// into deterministic cycle-safe DFS pre-order where any node whose parent is
// present in the same slice is placed immediately beneath its parent while
// preserving the relative sort order among sibling roots and sibling children.
func OrderSidebarTreeIndices(nodes []SidebarTreeNode) []int {
	n := len(nodes)
	if n == 0 {
		return nil
	}
	if n == 1 {
		return []int{0}
	}

	inGroup := make(map[string]bool, n)
	for _, node := range nodes {
		if id := strings.TrimSpace(node.ID); id != "" {
			inGroup[id] = true
		}
	}

	childrenByParent := make(map[string][]int)
	roots := make([]int, 0, n)
	for i, node := range nodes {
		id := strings.TrimSpace(node.ID)
		pid := strings.TrimSpace(node.ParentSessionID)
		if id != "" && pid != "" && pid != id && inGroup[pid] {
			childrenByParent[pid] = append(childrenByParent[pid], i)
		} else {
			roots = append(roots, i)
		}
	}
	if len(childrenByParent) == 0 {
		out := make([]int, n)
		for i := range out {
			out[i] = i
		}
		return out
	}

	visited := make([]bool, n)
	out := make([]int, 0, n)
	var visit func(idx int)
	visit = func(idx int) {
		if visited[idx] {
			return
		}
		visited[idx] = true
		out = append(out, idx)
		id := strings.TrimSpace(nodes[idx].ID)
		if id == "" {
			return
		}
		for _, childIdx := range childrenByParent[id] {
			visit(childIdx)
		}
	}

	for _, r := range roots {
		visit(r)
	}
	// Cycle fallback: ensure any disconnected pure-cycle nodes are still emitted deterministically.
	for i := 0; i < n; i++ {
		if !visited[i] {
			visit(i)
		}
	}
	return out
}

// OrderSessionsWithChildren arranges an already-sorted slice of sessions so any
// child whose parent is present in the same slice appears directly beneath its
// parent, preserving sibling sort order.
func OrderSessionsWithChildren(list []protocol.Session) []protocol.Session {
	if len(list) <= 1 {
		return list
	}
	nodes := make([]SidebarTreeNode, len(list))
	for i, s := range list {
		nodes[i] = SidebarTreeNode{ID: s.ID, ParentSessionID: s.ParentSessionID}
	}
	order := OrderSidebarTreeIndices(nodes)
	out := make([]protocol.Session, len(list))
	for i, srcIdx := range order {
		out[i] = list[srcIdx]
	}
	return out
}

// BuildSidebarTreeRows computes deterministic per-row nesting depth and tree
// connector metadata for an already-ordered group/bucket of SidebarTreeNodes.
// Only rows whose parent sits on the active contiguous ancestor stack above
// them are nested; children separated from their parent across independent
// sub-buckets (e.g., pinned vs settled in Attention view) cleanly stay detached
// at Depth == 0 instead of falsely branching off an intervening root.
func BuildSidebarTreeRows(nodes []SidebarTreeNode) []SidebarTreeRowMeta {
	n := len(nodes)
	if n == 0 {
		return nil
	}

	depth := make([]int, n)
	rootIdx := make([]int, n)
	stack := make([]int, 0, 4)
	lastRootIdx := 0

	for i, node := range nodes {
		id := strings.TrimSpace(node.ID)
		pid := strings.TrimSpace(node.ParentSessionID)
		matchedPos := -1
		if pid != "" && pid != id {
			for j := len(stack) - 1; j >= 0; j-- {
				if strings.TrimSpace(nodes[stack[j]].ID) == pid {
					matchedPos = j
					break
				}
			}
		}
		if matchedPos >= 0 {
			stack = stack[:matchedPos+1]
			depth[i] = len(stack)
			rootIdx[i] = stack[0]
			if id != "" {
				stack = append(stack, i)
			}
		} else {
			depth[i] = 0
			rootIdx[i] = i
			lastRootIdx = i
			if id != "" {
				stack = append(stack[:0], i)
			} else {
				stack = stack[:0]
			}
		}
	}

	out := make([]SidebarTreeRowMeta, n)
	for i := 0; i < n; i++ {
		d := depth[i]
		r := rootIdx[i]
		outerContinues := r < lastRootIdx
		var isLast bool
		var hasNested bool
		if d == 0 {
			isLast = !outerContinues
			hasNested = i+1 < n && depth[i+1] > 0 && rootIdx[i+1] == r
		} else {
			isLast = i+1 >= n || rootIdx[i+1] != r
		}
		out[i] = SidebarTreeRowMeta{
			Depth:              d,
			NestedUnderParent:  d > 0,
			HasNestedChildren:  hasNested,
			OuterStemContinues: outerContinues,
			IsLastBranch:       isLast,
		}
	}
	return out
}

// SidebarHostScopeEntry describes one host option in the top-level sidebar host
// scope bar and host-partitioned project sections shared across desktop and mobile.
type SidebarHostScopeEntry struct {
	HostID       string `json:"host_id"`
	Name         string `json:"name"`
	Transport    string `json:"transport,omitempty"`
	IsLocal      bool   `json:"is_local"`
	Connected    bool   `json:"connected"`
	ProjectCount int    `json:"project_count"`
	SessionCount int    `json:"session_count"`
}

// IsLocalHostIdentity reports whether the given host metadata refers to the local workstation host.
func IsLocalHostIdentity(hostID, hostName, transport string) bool {
	t := strings.ToLower(strings.TrimSpace(transport))
	if t == string(protocol.TransportLocal) {
		return true
	}
	if t != "" {
		return false
	}
	id := strings.TrimSpace(hostID)
	name := strings.TrimSpace(hostName)
	return id == "host-local" || id == "local" || strings.EqualFold(name, "local")
}

// CompareTimestampsDescZeroLast compares timestamps in descending order with
// zero timestamps placed last. Returns -1 if a precedes b, 1 if b precedes a.
func CompareTimestampsDescZeroLast(a, b time.Time) int {
	aZero, bZero := a.IsZero(), b.IsZero()
	if aZero && bZero {
		return 0
	}
	if aZero {
		return 1
	}
	if bZero {
		return -1
	}
	if a.After(b) {
		return -1
	}
	if b.After(a) {
		return 1
	}
	return 0
}

// SessionSortTimestamp returns the timestamp used to sort sess under order
// (CreatedAt falling back to UpdatedAt for created; UpdatedAt falling back to
// CreatedAt for updated/manual).
func SessionSortTimestamp(sess protocol.Session, order SidebarSortOrder) time.Time {
	if NormalizeSidebarSortOrder(string(order)) == SidebarSortCreated {
		if !sess.CreatedAt.IsZero() {
			return sess.CreatedAt
		}
		return sess.UpdatedAt
	}
	if !sess.UpdatedAt.IsZero() {
		return sess.UpdatedAt
	}
	return sess.CreatedAt
}

// ProjectSortTimestamp returns the fallback timestamp used for a project with
// no unarchived, non-ephemeral sessions under order.
func ProjectSortTimestamp(proj protocol.Project, order SidebarSortOrder) time.Time {
	if NormalizeSidebarSortOrder(string(order)) == SidebarSortCreated {
		if !proj.CreatedAt.IsZero() {
			return proj.CreatedAt
		}
		return proj.UpdatedAt
	}
	if !proj.UpdatedAt.IsZero() {
		return proj.UpdatedAt
	}
	return proj.CreatedAt
}

func normalizeScopeHostID(raw string) string {
	hid := strings.TrimSpace(raw)
	if hid == "" {
		return "host-local"
	}
	return hid
}

// SortSidebarHostScopeEntries orders host scope entries according to order:
//   - SidebarSortManual: local host first, then name asc, then HostID asc.
//   - SidebarSortUpdated / SidebarSortCreated: global descending order by the
//     latest timestamp across each host's unarchived, non-ephemeral sessions
//     (falling back to the latest project timestamp when no visible sessions
//     exist), with zero timestamps placed last; ties break by local-first,
//     lowercase name asc, then HostID asc.
func SortSidebarHostScopeEntries(
	entries []SidebarHostScopeEntry,
	projects []protocol.Project,
	sessions []protocol.Session,
	order SidebarSortOrder,
) {
	if len(entries) <= 1 {
		return
	}
	norm := NormalizeSidebarSortOrder(string(order))
	var maxSessionTS, maxProjectTS map[string]time.Time
	if norm != SidebarSortManual {
		maxSessionTS = make(map[string]time.Time)
		for _, sess := range sessions {
			if sess.Ephemeral || sess.Archived {
				continue
			}
			ts := SessionSortTimestamp(sess, norm)
			if ts.IsZero() {
				continue
			}
			hid := normalizeScopeHostID(sess.HostID)
			if cur := maxSessionTS[hid]; cur.IsZero() || ts.After(cur) {
				maxSessionTS[hid] = ts
			}
		}
		maxProjectTS = make(map[string]time.Time)
		for _, proj := range projects {
			ts := ProjectSortTimestamp(proj, norm)
			if ts.IsZero() {
				continue
			}
			hid := normalizeScopeHostID(proj.HostID)
			if cur := maxProjectTS[hid]; cur.IsZero() || ts.After(cur) {
				maxProjectTS[hid] = ts
			}
		}
	}
	effTS := func(hostID string) time.Time {
		hid := normalizeScopeHostID(hostID)
		if ts := maxSessionTS[hid]; !ts.IsZero() {
			return ts
		}
		return maxProjectTS[hid]
	}

	sort.SliceStable(entries, func(i, j int) bool {
		if norm != SidebarSortManual {
			if cmp := CompareTimestampsDescZeroLast(effTS(entries[i].HostID), effTS(entries[j].HostID)); cmp != 0 {
				return cmp < 0
			}
		}
		if entries[i].IsLocal != entries[j].IsLocal {
			return entries[i].IsLocal
		}
		ni := strings.ToLower(strings.TrimSpace(entries[i].Name))
		nj := strings.ToLower(strings.TrimSpace(entries[j].Name))
		if ni != nj {
			return ni < nj
		}
		return entries[i].HostID < entries[j].HostID
	})
}

// SortProjectsBySidebarOrder orders projects according to order:
//   - SidebarSortManual: preserves stable manual SortOrder semantics.
//   - SidebarSortUpdated / SidebarSortCreated: global descending order by the
//     latest timestamp across each project's unarchived, non-ephemeral sessions
//     (falling back to the project's own timestamp when no visible sessions
//     exist), with zero timestamps placed last; ties break by manual SortOrder,
//     lowercase name asc, then ID asc.
func SortProjectsBySidebarOrder(
	projects []protocol.Project,
	sessions []protocol.Session,
	order SidebarSortOrder,
) {
	if len(projects) <= 1 {
		return
	}
	norm := NormalizeSidebarSortOrder(string(order))
	if norm == SidebarSortManual {
		SortProjectsByManualOrderStable(projects)
		return
	}
	maxSessionTS := make(map[string]time.Time)
	for _, sess := range sessions {
		if sess.Ephemeral || sess.Archived {
			continue
		}
		pid := strings.TrimSpace(sess.ProjectID)
		if pid == "" {
			continue
		}
		ts := SessionSortTimestamp(sess, norm)
		if !ts.IsZero() && (maxSessionTS[pid].IsZero() || ts.After(maxSessionTS[pid])) {
			maxSessionTS[pid] = ts
		}
	}
	effTS := func(proj protocol.Project) time.Time {
		if ts := maxSessionTS[strings.TrimSpace(proj.ID)]; !ts.IsZero() {
			return ts
		}
		return ProjectSortTimestamp(proj, norm)
	}
	sort.SliceStable(projects, func(i, j int) bool {
		a, b := projects[i], projects[j]
		if cmp := CompareTimestampsDescZeroLast(effTS(a), effTS(b)); cmp != 0 {
			return cmp < 0
		}
		aManual := a.SortOrder > 0
		bManual := b.SortOrder > 0
		if aManual != bManual {
			return aManual
		}
		if aManual && a.SortOrder != b.SortOrder {
			return a.SortOrder < b.SortOrder
		}
		ni := strings.ToLower(strings.TrimSpace(a.Name))
		nj := strings.ToLower(strings.TrimSpace(b.Name))
		if ni != nj {
			return ni < nj
		}
		return a.ID < b.ID
	})
}

// BuildSidebarHostScopeEntries builds the canonical list of hosts in manual
// order (local host first, then remote hosts alphabetically by name,
// tie-breaking by host ID). Includes hosts with zero projects so newly paired
// remote servers are immediately selectable.
func BuildSidebarHostScopeEntries(snap StateSnapshot) []SidebarHostScopeEntry {
	return BuildSidebarHostScopeEntriesSorted(snap, SidebarSortManual)
}

// BuildSidebarHostScopeEntriesSorted builds the list of hosts for top-level
// sidebar host scoping ordered according to sortOrder.
func BuildSidebarHostScopeEntriesSorted(snap StateSnapshot, sortOrder SidebarSortOrder) []SidebarHostScopeEntry {
	byID := make(map[string]*SidebarHostScopeEntry, len(snap.Hosts))
	ensure := func(rawID string) *SidebarHostScopeEntry {
		hid := strings.TrimSpace(rawID)
		if hid == "" {
			hid = "host-local"
		}
		if e, ok := byID[hid]; ok {
			return e
		}
		e := &SidebarHostScopeEntry{
			HostID:  hid,
			Name:    hid,
			IsLocal: IsLocalHostIdentity(hid, hid, ""),
		}
		byID[hid] = e
		return e
	}

	for _, hs := range snap.Hosts {
		hid := strings.TrimSpace(hs.Host.ID)
		if hid == "" {
			continue
		}
		e := ensure(hid)
		if name := strings.TrimSpace(hs.Host.Name); name != "" {
			e.Name = name
		}
		tr := strings.TrimSpace(string(hs.ActiveMode))
		if tr == "" {
			tr = strings.TrimSpace(string(hs.Host.Mode))
		}
		if tr != "" {
			e.Transport = tr
		}
		e.IsLocal = IsLocalHostIdentity(hid, e.Name, e.Transport)
		e.Connected = hs.Phase == PhaseLive || hs.Host.Connected
	}

	seenProj := make(map[string]bool, len(snap.Projects))
	for _, p := range snap.Projects {
		if strings.TrimSpace(p.ID) != "" {
			if seenProj[p.ID] {
				continue
			}
			seenProj[p.ID] = true
		}
		e := ensure(p.HostID)
		e.ProjectCount++
	}

	sessions := make([]protocol.Session, 0, len(snap.Sessions))
	for _, sess := range snap.Sessions {
		if sess.Ephemeral || sess.Archived {
			continue
		}
		sessions = append(sessions, sess)
		e := ensure(sess.HostID)
		e.SessionCount++
	}

	out := make([]SidebarHostScopeEntry, 0, len(byID))
	for _, e := range byID {
		out = append(out, *e)
	}
	SortSidebarHostScopeEntries(out, snap.Projects, sessions, sortOrder)
	return out
}

// NormalizeSidebarHostFilter validates the active host filter against available
// host entries. Returns "" (All Hosts) when fewer than 2 hosts exist or the
// previously selected host is no longer present.
func NormalizeSidebarHostFilter(hostID string, entries []SidebarHostScopeEntry) string {
	trimmed := strings.TrimSpace(hostID)
	if trimmed == "" || len(entries) < 2 {
		return ""
	}
	for _, e := range entries {
		if strings.TrimSpace(e.HostID) == trimmed {
			return trimmed
		}
	}
	return ""
}

// HostSwitcherTone represents the semantic connection tone rendered by the
// top-level host switcher across desktop and mobile frontends.
type HostSwitcherTone string

const (
	HostSwitcherToneLive       HostSwitcherTone = "live"
	HostSwitcherToneConnecting HostSwitcherTone = "connecting"
	HostSwitcherToneOffline    HostSwitcherTone = "offline"
)

// HostSwitcherMode identifies which scope state the top-level host switcher
// trigger is presenting.
type HostSwitcherMode string

const (
	HostSwitcherModeEmpty      HostSwitcherMode = "empty"
	HostSwitcherModeSingleHost HostSwitcherMode = "single_host"
	HostSwitcherModeAllHosts   HostSwitcherMode = "all_hosts"
	HostSwitcherModeScopedHost HostSwitcherMode = "scoped_host"
)

// HostSwitcherSummary is the canonical Layer 1 projection backing the top-level
// host switcher trigger on both desktop (44px sidebar header) and mobile
// (Sessions top switcher bar).
type HostSwitcherSummary struct {
	Mode              HostSwitcherMode `json:"mode"`
	Tone              HostSwitcherTone `json:"tone"`
	SelectedHostID    string           `json:"selected_host_id,omitempty"`
	SelectedHostName  string           `json:"selected_host_name,omitempty"`
	SelectedIsLocal   bool             `json:"selected_is_local,omitempty"`
	ActiveConnecting  bool             `json:"active_connecting,omitempty"`
	ConnectingHostID  string           `json:"connecting_host_id,omitempty"`
	ConnectingName    string           `json:"connecting_name,omitempty"`
	ConnectingIsLocal bool             `json:"connecting_is_local,omitempty"`
	SyncPercent       int              `json:"sync_percent,omitempty"`
	SyncPercentKnown  bool             `json:"sync_percent_known,omitempty"`
	LiveCount         int              `json:"live_count"`
	TotalCount        int              `json:"total_count"`
	ReconnectHostID   string           `json:"reconnect_host_id,omitempty"`
}

// IsHostPhaseConnectingOrSyncing reports whether a host phase represents an
// active dial, relay fallback, or initial sequence sync transition.
func IsHostPhaseConnectingOrSyncing(phase ConnectionPhase) bool {
	switch phase {
	case PhaseConnectingLocal,
		PhaseConnectingSSH,
		PhaseConnectingWSS,
		PhaseFallbackRelay,
		PhaseSyncingSeq:
		return true
	default:
		return false
	}
}

// BuildHostSwitcherSummary derives the canonical top-level host switcher state
// from the ordered host scope entries, live HostState list, and active scope
// filter. When scoped to a specific host in multi-host mode, connection tone
// and inline reconnect target reflect that selected host rather than global
// connectivity across unrelated hosts.
func BuildHostSwitcherSummary(
	entries []SidebarHostScopeEntry,
	hosts []HostState,
	selectedHostFilter string,
) HostSwitcherSummary {
	hostsByID := make(map[string]HostState, len(hosts))
	for _, hs := range hosts {
		hid := strings.TrimSpace(hs.Host.ID)
		if hid == "" {
			continue
		}
		if _, exists := hostsByID[hid]; !exists {
			hostsByID[hid] = hs
		}
	}

	isEntryLive := func(e SidebarHostScopeEntry, hs *HostState) bool {
		if hs != nil {
			return hs.Phase == PhaseLive || (hs.Host.Connected && !IsHostPhaseConnectingOrSyncing(hs.Phase))
		}
		if len(hosts) == 0 {
			return e.Connected || e.IsLocal
		}
		return e.Connected
	}

	resolveHostState := func(hostID string) *HostState {
		hid := strings.TrimSpace(hostID)
		if hid == "" {
			hid = "host-local"
		}
		if hs, ok := hostsByID[hid]; ok {
			copyHS := hs
			return &copyHS
		}
		return nil
	}

	fillSyncProgress := func(out *HostSwitcherSummary, hs *HostState) {
		if hs == nil || hs.Phase != PhaseSyncingSeq {
			return
		}
		if pct, ok := SyncProgressPercent(hs.SyncLocalSeq, hs.SyncTargetSeq); ok {
			out.SyncPercent = pct
			out.SyncPercentKnown = true
		}
	}

	total := len(entries)
	if total == 0 {
		out := HostSwitcherSummary{
			Mode: HostSwitcherModeEmpty,
			Tone: HostSwitcherToneOffline,
		}
		for _, hs := range hosts {
			if IsHostPhaseConnectingOrSyncing(hs.Phase) {
				out.Tone = HostSwitcherToneConnecting
				out.ActiveConnecting = true
				out.ConnectingHostID = strings.TrimSpace(hs.Host.ID)
				out.ConnectingName = strings.TrimSpace(hs.Host.Name)
				if out.ConnectingName == "" {
					out.ConnectingName = out.ConnectingHostID
				}
				tr := strings.TrimSpace(string(hs.ActiveMode))
				if tr == "" {
					tr = strings.TrimSpace(string(hs.Host.Mode))
				}
				out.ConnectingIsLocal = IsLocalHostIdentity(out.ConnectingHostID, out.ConnectingName, tr)
				hsCopy := hs
				fillSyncProgress(&out, &hsCopy)
				break
			}
		}
		return out
	}

	liveCount := 0
	var firstConnectingEntry *SidebarHostScopeEntry
	var firstConnectingHS *HostState
	var firstOfflineReconnectID string

	for i := range entries {
		e := entries[i]
		hs := resolveHostState(e.HostID)
		if hs != nil && IsHostPhaseConnectingOrSyncing(hs.Phase) && firstConnectingHS == nil {
			eCopy := e
			firstConnectingEntry = &eCopy
			firstConnectingHS = hs
		}
		if isEntryLive(e, hs) {
			liveCount++
		} else if firstOfflineReconnectID == "" && hs != nil && !IsHostPhaseConnectingOrSyncing(hs.Phase) {
			if hid := strings.TrimSpace(hs.Host.ID); hid != "" {
				firstOfflineReconnectID = hid
			}
		}
	}

	effFilter := NormalizeSidebarHostFilter(selectedHostFilter, entries)
	applyFocusedEntry := func(mode HostSwitcherMode, e SidebarHostScopeEntry) HostSwitcherSummary {
		hs := resolveHostState(e.HostID)
		out := HostSwitcherSummary{
			Mode:             mode,
			SelectedHostID:   e.HostID,
			SelectedHostName: e.Name,
			SelectedIsLocal:  e.IsLocal,
			LiveCount:        liveCount,
			TotalCount:       total,
		}
		if hs != nil && IsHostPhaseConnectingOrSyncing(hs.Phase) {
			out.Tone = HostSwitcherToneConnecting
			out.ActiveConnecting = true
			out.ConnectingHostID = e.HostID
			out.ConnectingName = e.Name
			out.ConnectingIsLocal = e.IsLocal
			fillSyncProgress(&out, hs)
			return out
		}
		if isEntryLive(e, hs) {
			out.Tone = HostSwitcherToneLive
			return out
		}
		out.Tone = HostSwitcherToneOffline
		if hs != nil {
			out.ReconnectHostID = strings.TrimSpace(hs.Host.ID)
		}
		return out
	}

	if total == 1 {
		return applyFocusedEntry(HostSwitcherModeSingleHost, entries[0])
	}

	if effFilter != "" {
		for _, e := range entries {
			if strings.TrimSpace(e.HostID) == effFilter {
				return applyFocusedEntry(HostSwitcherModeScopedHost, e)
			}
		}
	}

	out := HostSwitcherSummary{
		Mode:       HostSwitcherModeAllHosts,
		LiveCount:  liveCount,
		TotalCount: total,
	}
	if firstConnectingHS != nil && firstConnectingEntry != nil {
		out.Tone = HostSwitcherToneConnecting
		out.ActiveConnecting = true
		out.ConnectingHostID = firstConnectingEntry.HostID
		out.ConnectingName = firstConnectingEntry.Name
		out.ConnectingIsLocal = firstConnectingEntry.IsLocal
		fillSyncProgress(&out, firstConnectingHS)
		return out
	}
	if liveCount > 0 {
		out.Tone = HostSwitcherToneLive
		return out
	}
	out.Tone = HostSwitcherToneOffline
	out.ReconnectHostID = firstOfflineReconnectID
	return out
}

// FilterSnapshotByHost returns a StateSnapshot scoped to hostID, or snap untouched
// when hostID is empty (All Hosts).
func FilterSnapshotByHost(snap StateSnapshot, hostID string) StateSnapshot {
	target := strings.TrimSpace(hostID)
	if target == "" {
		return snap
	}
	matchesHost := func(raw string) bool {
		hid := strings.TrimSpace(raw)
		if hid == "" {
			hid = "host-local"
		}
		return hid == target
	}

	hosts := make([]HostState, 0, 1)
	for _, hs := range snap.Hosts {
		if matchesHost(hs.Host.ID) {
			hosts = append(hosts, hs)
		}
	}
	projects := make([]protocol.Project, 0, len(snap.Projects))
	for _, p := range snap.Projects {
		if matchesHost(p.HostID) {
			projects = append(projects, p)
		}
	}
	sessions := make(map[string]protocol.Session, len(snap.Sessions))
	for k, s := range snap.Sessions {
		if matchesHost(s.HostID) {
			sessions[k] = s
		}
	}
	approvals := make(map[string][]protocol.ApprovalRequest, len(snap.Approvals))
	for sid, list := range snap.Approvals {
		if _, ok := sessions[sid]; ok {
			approvals[sid] = list
		}
	}

	out := snap
	out.Hosts = hosts
	out.Projects = projects
	out.Sessions = sessions
	out.Approvals = approvals
	return out
}

func nonEmptyString(vals ...string) string {
	for _, v := range vals {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}

// CompareProjectsForDisplay defines the canonical cross-platform project display
// order within and across hosts:
//  1. HostID ascending (host partitioning)
//  2. Manually ordered projects (SortOrder > 0) before unordered projects (SortOrder == 0)
//  3. Ascending positive SortOrder
//  4. Deterministic tie-break by project ID ascending
func CompareProjectsForDisplay(a, b protocol.Project) bool {
	if a.HostID != b.HostID {
		return a.HostID < b.HostID
	}
	aManual := a.SortOrder > 0
	bManual := b.SortOrder > 0
	if aManual != bManual {
		return aManual
	}
	if aManual && a.SortOrder != b.SortOrder {
		return a.SortOrder < b.SortOrder
	}
	return a.ID < b.ID
}

// SortProjectsForDisplay sorts projects in-place using CompareProjectsForDisplay.
func SortProjectsForDisplay(projects []protocol.Project) {
	sort.Slice(projects, func(i, j int) bool {
		return CompareProjectsForDisplay(projects[i], projects[j])
	})
}

// SortProjectsByManualOrderStable stably orders projects that carry a positive
// manual SortOrder ahead of unordered (SortOrder == 0) projects while preserving
// the caller's relative order among equal or unordered entries.
func SortProjectsByManualOrderStable(projects []protocol.Project) {
	hasManual := false
	for _, p := range projects {
		if p.SortOrder > 0 {
			hasManual = true
			break
		}
	}
	if !hasManual {
		return
	}
	sort.SliceStable(projects, func(i, j int) bool {
		ai := projects[i].SortOrder
		aj := projects[j].SortOrder
		if (ai > 0) != (aj > 0) {
			return ai > 0
		}
		if ai > 0 && ai != aj {
			return ai < aj
		}
		return false
	})
}

// ReorderProjectIDs returns a new deduplicated slice with the element at fromIdx
// moved to toIdx (clamped to valid bounds). Returns nil when currentIDs is empty
// or the move is a no-op.
func ReorderProjectIDs(currentIDs []string, fromIdx, toIdx int) []string {
	clean := make([]string, 0, len(currentIDs))
	seen := make(map[string]struct{}, len(currentIDs))
	for _, raw := range currentIDs {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		clean = append(clean, id)
	}
	if len(clean) < 2 || fromIdx < 0 || fromIdx >= len(clean) {
		return nil
	}
	if toIdx < 0 {
		toIdx = 0
	}
	if toIdx >= len(clean) {
		toIdx = len(clean) - 1
	}
	if fromIdx == toIdx {
		return nil
	}
	moved := clean[fromIdx]
	without := make([]string, 0, len(clean)-1)
	without = append(without, clean[:fromIdx]...)
	without = append(without, clean[fromIdx+1:]...)

	out := make([]string, 0, len(clean))
	out = append(out, without[:toIdx]...)
	out = append(out, moved)
	out = append(out, without[toIdx:]...)
	return out
}

// ReorderVisibleProjectIDs maps a reorder gesture performed over a filtered subset
// of visible project IDs back onto the full ordered list of projects on the same
// host so filtered-out projects retain their relative positions and are never lost.
func ReorderVisibleProjectIDs(allHostIDs, visibleIDs []string, draggedID, targetID string, insertAfter bool) []string {
	dragged := strings.TrimSpace(draggedID)
	target := strings.TrimSpace(targetID)
	if dragged == "" || target == "" || dragged == target {
		return nil
	}
	full := make([]string, 0, len(allHostIDs))
	seen := make(map[string]struct{}, len(allHostIDs))
	for _, raw := range allHostIDs {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		full = append(full, id)
	}
	if len(full) < 2 {
		return nil
	}
	dragIdx := -1
	targetIdx := -1
	for i, id := range full {
		if id == dragged {
			dragIdx = i
		}
		if id == target {
			targetIdx = i
		}
	}
	if dragIdx < 0 || targetIdx < 0 {
		return nil
	}

	without := make([]string, 0, len(full)-1)
	without = append(without, full[:dragIdx]...)
	without = append(without, full[dragIdx+1:]...)

	insertPos := -1
	for i, id := range without {
		if id == target {
			if insertAfter {
				insertPos = i + 1
			} else {
				insertPos = i
			}
			break
		}
	}
	if insertPos < 0 {
		return nil
	}

	out := make([]string, 0, len(full))
	out = append(out, without[:insertPos]...)
	out = append(out, dragged)
	out = append(out, without[insertPos:]...)

	// Guard against no-op moves (e.g. dropping immediately before next item or after previous item).
	changed := false
	for i := range full {
		if full[i] != out[i] {
			changed = true
			break
		}
	}
	if !changed {
		return nil
	}
	_ = visibleIDs
	return out
}
