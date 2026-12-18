package client

import (
	"sort"
	"strings"

	"github.com/xinghe98/skein/pkg/protocol"
)

// ActiveSubagentItem represents a deduplicated, actively running or approval-waiting
// child subagent / colleague spawned from a parent session. It unifies live daemon
// child sessions (including ephemeral cross-harness spawns via peer.spawn) with
// in-harness subagent WorkLog/ToolCall entries so desktop and mobile UIs can keep
// a calm, pinned visibility tray above the composer and roll up parent working
// status in the sidebar without conflating parent turn execution with child work.
type ActiveSubagentItem struct {
	ID                   string               `json:"id"`
	ChildSessionID       string               `json:"child_session_id,omitempty"`
	HostID               string               `json:"host_id,omitempty"`
	Title                string               `json:"title"`
	Harness              protocol.HarnessKind `json:"harness,omitempty"`
	Model                string               `json:"model,omitempty"`
	ReasoningEffort      string               `json:"reasoning_effort,omitempty"`
	Role                 string               `json:"role,omitempty"`
	Ephemeral            bool                 `json:"ephemeral,omitempty"`
	WaitingApproval      bool                 `json:"waiting_approval,omitempty"`
	PendingApprovalCount int                  `json:"pending_approval_count,omitempty"`
	ActivityDetail       string               `json:"activity_detail,omitempty"`
	StartedAtMs          int64                `json:"started_at_ms,omitempty"`
	UpdatedAtMs          int64                `json:"updated_at_ms,omitempty"`
	SourceItemID         string               `json:"source_item_id,omitempty"`
}

// ParentActiveSubagentRollup summarizes active subagent state for one parent session.
type ParentActiveSubagentRollup struct {
	Count           int
	WaitingApproval bool
	ApprovalCount   int
}

// BuildActiveSubagentsByParent scans snap once and returns every parent session's
// deduplicated active subagent list (cross-harness child sessions + active in-harness
// subagent timeline entries), deterministically ordered with approval-waiting items first.
func BuildActiveSubagentsByParent(snap StateSnapshot) map[string][]ActiveSubagentItem {
	// Index all sessions cleanly by ID.
	allSessions := make(map[string]protocol.Session, len(snap.Sessions))
	childrenByParent := make(map[string][]protocol.Session)
	parentIDs := make(map[string]struct{}, len(snap.Sessions))
	for mapKey, sess := range snap.Sessions {
		if strings.TrimSpace(sess.ID) == "" {
			sess.ID = strings.TrimSpace(mapKey)
		}
		if sess.ID == "" {
			continue
		}
		allSessions[sess.ID] = sess
		if !sess.Archived {
			parentIDs[sess.ID] = struct{}{}
		}
		if pid := strings.TrimSpace(sess.ParentSessionID); pid != "" && pid != sess.ID {
			childrenByParent[pid] = append(childrenByParent[pid], sess)
			parentIDs[pid] = struct{}{}
		}
	}

	out := make(map[string][]ActiveSubagentItem)
	for pid := range parentIDs {
		parentSess, hasParent := allSessions[pid]
		if hasParent && parentSess.Archived {
			continue
		}
		items := resolveActiveSubagentsWithIndex(snap, allSessions, childrenByParent[pid], pid)
		if len(items) > 0 {
			out[pid] = items
		}
	}
	return out
}

// ResolveActiveSubagentsForParent returns the deduplicated list of currently active
// (running or approval-waiting) subagents belonging to parentID.
func ResolveActiveSubagentsForParent(snap StateSnapshot, parentID string) []ActiveSubagentItem {
	pid := strings.TrimSpace(parentID)
	if pid == "" {
		return nil
	}
	allSessions := make(map[string]protocol.Session, len(snap.Sessions))
	var children []protocol.Session
	for mapKey, sess := range snap.Sessions {
		if strings.TrimSpace(sess.ID) == "" {
			sess.ID = strings.TrimSpace(mapKey)
		}
		if sess.ID == "" {
			continue
		}
		allSessions[sess.ID] = sess
		if strings.TrimSpace(sess.ParentSessionID) == pid && sess.ID != pid {
			children = append(children, sess)
		}
	}
	if parentSess, ok := allSessions[pid]; ok && parentSess.Archived {
		return nil
	}
	return resolveActiveSubagentsWithIndex(snap, allSessions, children, pid)
}

// RollupParentActiveSubagents computes a compact status rollup for parentID from
// a precomputed BuildActiveSubagentsByParent map.
func RollupParentActiveSubagents(activeByParent map[string][]ActiveSubagentItem, parentID string) ParentActiveSubagentRollup {
	items := activeByParent[strings.TrimSpace(parentID)]
	if len(items) == 0 {
		return ParentActiveSubagentRollup{}
	}
	r := ParentActiveSubagentRollup{Count: len(items)}
	for _, it := range items {
		if it.WaitingApproval {
			r.WaitingApproval = true
			if it.PendingApprovalCount > 0 {
				r.ApprovalCount += it.PendingApprovalCount
			} else {
				r.ApprovalCount++
			}
		}
	}
	return r
}

func resolveActiveSubagentsWithIndex(
	snap StateSnapshot,
	allSessions map[string]protocol.Session,
	children []protocol.Session,
	parentID string,
) []ActiveSubagentItem {
	parentTL := snap.Timelines[parentID]
	// Pre-index parent subagent ActivityItems by ChildSessionID so live child sessions
	// can inherit rich title/model/role/source-item metadata without duplicating rows.
	var parentSubagentItems []ActivityItem
	parentByChildID := make(map[string]ActivityItem)
	if parentTL != nil && (len(parentTL.ToolCalls) > 0 || len(parentTL.WorkLog) > 0) {
		summary := SummarizeActivity(parentTL.ToolCalls, parentTL.WorkLog)
		for _, item := range summary.Items {
			if item.Category != ActivityCategorySubagent {
				continue
			}
			parentSubagentItems = append(parentSubagentItems, item)
			if item.Collab != nil {
				if cid := strings.TrimSpace(item.Collab.ChildSessionID); cid != "" {
					// Prefer active or newer item when multiple colleague cards reference
					// the same child session (e.g. spawn card + follow-up wait/check card).
					if prev, exists := parentByChildID[cid]; !exists || (item.Active && !prev.Active) || item.Seq > prev.Seq {
						parentByChildID[cid] = item
					}
				}
			}
		}
	}

	byKey := make(map[string]ActiveSubagentItem)
	settledChildIDs := make(map[string]bool)

	// 1. Authoritative live child sessions from snap.Sessions.
	for _, child := range children {
		if child.Archived {
			settledChildIDs[child.ID] = true
			continue
		}
		approvals := snap.Approvals[child.ID]
		apprCount := max(child.UnreadApprovals, len(approvals))
		waitingApproval := child.Status == protocol.SessionWaitingApproval || apprCount > 0
		if waitingApproval && apprCount == 0 {
			apprCount = 1
		}
		running := !waitingApproval && IsSessionEffectivelyRunning(child, snap.Timelines[child.ID])
		if !waitingApproval && !running {
			settledChildIDs[child.ID] = true
			continue
		}

		linked, hasLinked := parentByChildID[child.ID]
		title := resolveActiveChildTitle(child, linked, hasLinked)
		harness := EffectiveLastTurnHarness(child)
		if harness == "" && hasLinked && linked.Collab != nil {
			harness = linked.Collab.Harness
		}
		model := strings.TrimSpace(child.Model)
		if model == "" && hasLinked && linked.Collab != nil {
			model = firstNonEmptyStr(linked.Collab.ModelDisplay, linked.Collab.ModelRaw)
		}
		effort := strings.TrimSpace(child.ReasoningEffort)
		if effort == "" && hasLinked && linked.Collab != nil {
			effort = strings.TrimSpace(linked.Collab.Effort)
		}
		role := strings.TrimSpace(child.Role)
		if role == "" && hasLinked && linked.Collab != nil {
			role = strings.TrimSpace(linked.Collab.Role)
		}
		detail := resolveActiveChildDetail(snap, child, linked, hasLinked)
		startedAtMs := int64(0)
		if !child.CreatedAt.IsZero() {
			startedAtMs = child.CreatedAt.UnixMilli()
		}
		updatedAtMs := startedAtMs
		if !child.UpdatedAt.IsZero() {
			updatedAtMs = child.UpdatedAt.UnixMilli()
		}
		sourceItemID := ""
		if hasLinked {
			sourceItemID = linked.ID
		}

		key := "sess:" + child.ID
		byKey[key] = ActiveSubagentItem{
			ID:                   key,
			ChildSessionID:       child.ID,
			HostID:               strings.TrimSpace(child.HostID),
			Title:                title,
			Harness:              harness,
			Model:                model,
			ReasoningEffort:      effort,
			Role:                 role,
			Ephemeral:            child.Ephemeral,
			WaitingApproval:      waitingApproval,
			PendingApprovalCount: apprCount,
			ActivityDetail:       detail,
			StartedAtMs:          startedAtMs,
			UpdatedAtMs:          updatedAtMs,
			SourceItemID:         sourceItemID,
		}
	}

	// 2. Active parent timeline subagent entries (handles in-harness subagents with no
	// child session, plus cross-harness spawns while bootstrapping before SessionCreated arrives).
	for _, item := range parentSubagentItems {
		if !isTimelineSubagentItemActive(item) {
			continue
		}
		cid := ""
		if item.Collab != nil {
			cid = strings.TrimSpace(item.Collab.ChildSessionID)
		}
		if cid != "" {
			if _, already := byKey["sess:"+cid]; already {
				continue
			}
			// If we have an authoritative session record for cid and it has settled, trust
			// the session state so stale/lagging WorkLog entries never produce ghost badges.
			if settledChildIDs[cid] {
				continue
			}
			if sess, exists := allSessions[cid]; exists {
				if sess.Archived {
					continue
				}
				approvals := snap.Approvals[cid]
				apprCount := max(sess.UnreadApprovals, len(approvals))
				waitingApproval := sess.Status == protocol.SessionWaitingApproval || apprCount > 0
				running := !waitingApproval && IsSessionEffectivelyRunning(sess, snap.Timelines[cid])
				if !waitingApproval && !running {
					continue
				}
				if waitingApproval && apprCount == 0 {
					apprCount = 1
				}
				key := "sess:" + cid
				byKey[key] = ActiveSubagentItem{
					ID:                   key,
					ChildSessionID:       cid,
					HostID:               strings.TrimSpace(sess.HostID),
					Title:                resolveActiveChildTitle(sess, item, true),
					Harness:              EffectiveLastTurnHarness(sess),
					Model:                firstNonEmptyStr(sess.Model, item.Collab.ModelDisplay, item.Collab.ModelRaw),
					ReasoningEffort:      firstNonEmptyStr(sess.ReasoningEffort, item.Collab.Effort),
					Role:                 firstNonEmptyStr(sess.Role, item.Collab.Role),
					Ephemeral:            sess.Ephemeral,
					WaitingApproval:      waitingApproval,
					PendingApprovalCount: apprCount,
					ActivityDetail:       resolveActiveChildDetail(snap, sess, item, true),
					StartedAtMs:          unixMilliOrZero(sess.CreatedAt),
					UpdatedAtMs:          unixMilliOrZero(sess.UpdatedAt),
					SourceItemID:         item.ID,
				}
				continue
			}
			// Child session not yet projected (bootstrapping): include by sess key.
			key := "sess:" + cid
			byKey[key] = buildActiveSubagentFromActivityItem(key, cid, item)
			continue
		}

		// Pure in-harness subagent without a separate daemon child session.
		key := "item:" + strings.TrimSpace(item.ID)
		if key == "item:" {
			continue
		}
		if _, exists := byKey[key]; !exists {
			byKey[key] = buildActiveSubagentFromActivityItem(key, "", item)
		}
	}

	if len(byKey) == 0 {
		return nil
	}
	items := make([]ActiveSubagentItem, 0, len(byKey))
	for _, it := range byKey {
		items = append(items, it)
	}
	sort.Slice(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if a.WaitingApproval != b.WaitingApproval {
			return a.WaitingApproval
		}
		if a.UpdatedAtMs != b.UpdatedAtMs {
			return a.UpdatedAtMs > b.UpdatedAtMs
		}
		if a.StartedAtMs != b.StartedAtMs {
			return a.StartedAtMs > b.StartedAtMs
		}
		return a.ID < b.ID
	})
	return items
}

func isTimelineSubagentItemActive(item ActivityItem) bool {
	if item.Category != ActivityCategorySubagent {
		return false
	}
	if item.Collab != nil {
		switch strings.ToLower(strings.TrimSpace(item.Collab.Phase)) {
		case "reported", "failed", "pending":
			return false
		case "working":
			return true
		}
	}
	return item.Active && NormalizeActivityStatus(item.Status) == "running"
}

func buildActiveSubagentFromActivityItem(key, childSessionID string, item ActivityItem) ActiveSubagentItem {
	out := ActiveSubagentItem{
		ID:             key,
		ChildSessionID: childSessionID,
		SourceItemID:   item.ID,
		Title:          strings.TrimSpace(item.Title),
	}
	if item.Collab != nil {
		out.Title = firstNonEmptyStr(item.Collab.DisplayName, item.Title, item.Collab.Role)
		out.Harness = item.Collab.Harness
		out.Model = firstNonEmptyStr(item.Collab.ModelDisplay, item.Collab.ModelRaw)
		out.ReasoningEffort = strings.TrimSpace(item.Collab.Effort)
		out.Role = strings.TrimSpace(item.Collab.Role)
		out.Ephemeral = item.Collab.Ephemeral
		out.ActivityDetail = NormalizeComposerDraftText(firstNonEmptyStr(item.Collab.Summary, item.Summary), 72)
	} else {
		out.ActivityDetail = NormalizeComposerDraftText(item.Summary, 72)
	}
	if out.Title == "" {
		out.Title = childSessionID
	}
	return out
}

func resolveActiveChildTitle(child protocol.Session, linked ActivityItem, hasLinked bool) string {
	if t := strings.TrimSpace(child.Title); t != "" {
		return t
	}
	if hasLinked {
		if linked.Collab != nil {
			if dn := strings.TrimSpace(linked.Collab.DisplayName); dn != "" {
				return dn
			}
		}
		if t := strings.TrimSpace(linked.Title); t != "" {
			return t
		}
	}
	if r := strings.TrimSpace(child.Role); r != "" {
		return r
	}
	return child.ID
}

func resolveActiveChildDetail(snap StateSnapshot, child protocol.Session, linked ActivityItem, hasLinked bool) string {
	if childTL := snap.Timelines[child.ID]; childTL != nil {
		live := ResolveTimelineLiveStatusFromSnapshot(child, childTL, "", len(snap.Approvals[child.ID]) > 0, false, false)
		if d := strings.TrimSpace(live.Detail); d != "" {
			return NormalizeComposerDraftText(d, 72)
		}
	}
	if presence, ok := snap.PeerPresences[child.ID]; ok {
		if intent := strings.TrimSpace(presence.CurrentIntent); intent != "" {
			return NormalizeComposerDraftText(intent, 72)
		}
		if tool := strings.TrimSpace(presence.ActiveTool); tool != "" {
			return NormalizeComposerDraftText(tool, 72)
		}
	}
	if hasLinked && linked.Collab != nil {
		if n := len(linked.Collab.Updates); n > 0 {
			if u := strings.TrimSpace(linked.Collab.Updates[n-1].Text); u != "" {
				return NormalizeComposerDraftText(u, 72)
			}
		}
		if sum := strings.TrimSpace(linked.Collab.Summary); sum != "" && !strings.EqualFold(sum, strings.TrimSpace(child.Title)) {
			return NormalizeComposerDraftText(sum, 72)
		}
	}
	return ""
}

func firstNonEmptyStr(vals ...string) string {
	for _, v := range vals {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}

func unixMilliOrZero(t interface{ IsZero() bool; UnixMilli() int64 }) int64 {
	if t == nil || t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}
