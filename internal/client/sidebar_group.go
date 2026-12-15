package client

import (
	"sort"
	"strings"
	"time"

	"github.com/xinghe98/skein/pkg/protocol"
)

// SidebarGroupMode defines the canonical 6-mode session classification
// modes shared across desktop and mobile clients.
type SidebarGroupMode string

const (
	SidebarGroupProjects  SidebarGroupMode = "projects"  // Default: collapsible project groups
	SidebarGroupAttention SidebarGroupMode = "attention" // Attention Inbox (active + Working/Settled shelves)
	SidebarGroupStatus    SidebarGroupMode = "status"    // Needs You / Working / Settled buckets
	SidebarGroupHost      SidebarGroupMode = "host"      // Grouped by host / environment
	SidebarGroupHarness   SidebarGroupMode = "harness"   // Grouped by agent provider / harness
	SidebarGroupRecent    SidebarGroupMode = "recent"    // Flat chronological list
)

// SidebarSortOrder controls thread ordering within sidebar groups and flat lists
// (updated_at vs created_at).
type SidebarSortOrder string

const (
	SidebarSortUpdated SidebarSortOrder = "updated" // Default: recent activity (UpdatedAt desc)
	SidebarSortCreated SidebarSortOrder = "created" // Stable creation order (CreatedAt desc)
)

// AllSidebarGroupModes returns all supported classification modes in canonical display order.
func AllSidebarGroupModes() []SidebarGroupMode {
	return []SidebarGroupMode{
		SidebarGroupProjects,
		SidebarGroupAttention,
		SidebarGroupStatus,
		SidebarGroupHost,
		SidebarGroupHarness,
		SidebarGroupRecent,
	}
}

// AllSidebarSortOrders returns all supported sort orders in canonical display order.
func AllSidebarSortOrders() []SidebarSortOrder {
	return []SidebarSortOrder{
		SidebarSortUpdated,
		SidebarSortCreated,
	}
}

// IsValidSidebarGroupMode reports whether raw is a recognized classification mode.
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

// NormalizeSidebarGroupMode returns a valid SidebarGroupMode, defaulting to projects.
func NormalizeSidebarGroupMode(raw string) SidebarGroupMode {
	mode := SidebarGroupMode(strings.ToLower(strings.TrimSpace(raw)))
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
	case SidebarSortUpdated, SidebarSortCreated:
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

// CanonicalHarnessKind normalizes harness aliases ("antigravity" -> "agy",
// "factory" -> "droid") for consistent cross-platform deduplication.
func CanonicalHarnessKind(raw protocol.HarnessKind) protocol.HarnessKind {
	s := strings.ToLower(strings.TrimSpace(string(raw)))
	switch s {
	case "":
		return ""
	case "antigravity":
		return protocol.HarnessAntigravity
	case "factory":
		return protocol.HarnessDroid
	default:
		return protocol.HarnessKind(s)
	}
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
		return prependPinnedGroup(pinned, groupSessionsByProject(snap, unpinned, projectByID, hostByID, q))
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
		ids := extractSessionIDs(sessions)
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
		return prependPinnedGroup(pinned, groupSessionsByProject(snap, unpinned, projectByID, hostByID, q))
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
	ids := extractSessionIDs(pinned)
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
	projectByID map[string]protocol.Project,
	hostByID map[string]HostState,
	query string,
) []SidebarGroup {
	byProj := make(map[string][]protocol.Session)
	for _, sess := range sessions {
		pid := strings.TrimSpace(sess.ProjectID)
		if pid == "" {
			pid = "unassigned"
		}
		byProj[pid] = append(byProj[pid], sess)
	}

	var out []SidebarGroup
	seen := make(map[string]bool, len(snap.Projects))
	for _, proj := range snap.Projects {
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
		ids := extractSessionIDs(list)
		out = append(out, SidebarGroup{
			Key:        "project:" + proj.ID,
			Kind:       "project",
			Label:      nonEmptyString(proj.Name, proj.ID),
			Subtitle:   hostLabel,
			ProjectID:  proj.ID,
			HostID:     proj.HostID,
			SessionIDs: ids,
			TotalCount: len(ids),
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
		ids := extractSessionIDs(list)
		label := pid
		if p, ok := projectByID[pid]; ok && strings.TrimSpace(p.Name) != "" {
			label = p.Name
		}
		out = append(out, SidebarGroup{
			Key:        "project:" + pid,
			Kind:       "project",
			Label:      label,
			ProjectID:  pid,
			SessionIDs: ids,
			TotalCount: len(ids),
		})
	}
	if out == nil {
		return []SidebarGroup{}
	}
	return out
}

func groupSessionsForAttention(snap StateSnapshot, sessions []protocol.Session) []SidebarGroup {
	var pinned, needsYou, working, settled []string
	for _, sess := range sessions {
		if sess.Pinned && !sess.Archived {
			pinned = append(pinned, sess.ID)
			continue
		}
		hasAppr := len(snap.Approvals[sess.ID]) > 0 || sess.UnreadApprovals > 0
		effStatus := sess.Status
		if effStatus != protocol.SessionWaitingApproval && effStatus != protocol.SessionError &&
			IsSessionEffectivelyRunning(sess, snap.Timelines[sess.ID]) {
			effStatus = protocol.SessionRunning
		}
		switch SessionStatusBucket(effStatus, hasAppr) {
		case "needs_you":
			needsYou = append(needsYou, sess.ID)
		case "working":
			working = append(working, sess.ID)
		default:
			settled = append(settled, sess.ID)
		}
	}
	ordered := make([]string, 0, len(sessions))
	ordered = append(ordered, pinned...)
	ordered = append(ordered, needsYou...)
	ordered = append(ordered, working...)
	ordered = append(ordered, settled...)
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
	buckets := map[string][]string{
		"needs_you": nil,
		"working":   nil,
		"settled":   nil,
	}
	for _, sess := range sessions {
		hasAppr := len(snap.Approvals[sess.ID]) > 0 || sess.UnreadApprovals > 0
		effStatus := sess.Status
		if effStatus != protocol.SessionWaitingApproval && effStatus != protocol.SessionError &&
			IsSessionEffectivelyRunning(sess, snap.Timelines[sess.ID]) {
			effStatus = protocol.SessionRunning
		}
		b := SessionStatusBucket(effStatus, hasAppr)
		buckets[b] = append(buckets[b], sess.ID)
	}
	order := []string{"needs_you", "working", "settled"}
	out := make([]SidebarGroup, 0, len(order))
	for _, key := range order {
		ids := buckets[key]
		if len(ids) == 0 {
			continue
		}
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
		ids := extractSessionIDs(list)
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

	canonicalOrder := []protocol.HarnessKind{
		protocol.HarnessCodex,
		protocol.HarnessOMP,
		protocol.HarnessOpenCode,
		protocol.HarnessAntigravity,
		protocol.HarnessDroid,
	}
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
		ids := extractSessionIDs(byHarness[h])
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
	if sess.SourceContext != nil && strings.Contains(strings.ToLower(sess.SourceContext.Branch), q) {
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

func nonEmptyString(vals ...string) string {
	for _, v := range vals {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}
