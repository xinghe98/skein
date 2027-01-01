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
	BackgroundWaiting    bool                 `json:"background_waiting,omitempty"`
	ActivityDetail       string               `json:"activity_detail,omitempty"`
	StartedAtMs          int64                `json:"started_at_ms,omitempty"`
	UpdatedAtMs          int64                `json:"updated_at_ms,omitempty"`
	SourceItemID         string               `json:"source_item_id,omitempty"`
}

// ParentActiveSubagentRollup summarizes active subagent state for one parent session.
type ParentActiveSubagentRollup struct {
	Count           int
	BackgroundCount int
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
		if it.BackgroundWaiting {
			r.BackgroundCount++
		}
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
	parentSess, hasParent := allSessions[parentID]
	parentRunning := hasParent && IsSessionEffectivelyRunning(parentSess, parentTL)
	latestTurn := resolveLatestTimelineTurn(parentTL)
	// Pre-index parent subagent ActivityItems by ChildSessionID so live child sessions
	// can inherit rich title/model/role/source-item metadata without duplicating rows.
	// Prefer canonical parentTL.ActivitySummary over recomputing from ToolCalls/WorkLog
	// so mobile-compacted snapshots (whose ToolCalls have stripped Input/Output) preserve
	// full colleague metadata and phase.
	var parentSubagentItems []ActivityItem
	parentByChildID := make(map[string]ActivityItem)
	if parentTL != nil {
		var summary ActivitySummary
		switch {
		case parentTL.ActivitySummary != nil && len(parentTL.ActivitySummary.Items) > 0:
			summary = *parentTL.ActivitySummary
		case len(parentTL.ToolCalls) > 0 || len(parentTL.WorkLog) > 0:
			summary = SummarizeActivity(parentTL.ToolCalls, parentTL.WorkLog)
		}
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
	bgSummary := ResolveBackgroundActivitySummary(parentSess)
	bgWaitingIDs := resolveBackgroundWaitingDispatchedIDs(parentSess, hasParent && !parentRunning, parentSubagentItems)
	bgStartByItemID := resolveBackgroundWaitingStartTimes(parentSess, parentSubagentItems)
	for _, item := range parentSubagentItems {
		itemTurnActive := isParentTurnActiveForSubagentItem(parentTL, parentRunning, latestTurn, item)
		itemIDTrim := strings.TrimSpace(item.ID)
		isBgWaiting := !itemTurnActive && bgWaitingIDs[itemIDTrim]
		if !isTimelineSubagentItemActive(item, itemTurnActive) && !isBgWaiting {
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
			built := buildActiveSubagentFromActivityItem(key, cid, item)
			built.BackgroundWaiting = isBgWaiting
			if isBgWaiting && built.StartedAtMs == 0 {
				built.StartedAtMs = bgStartByItemID[itemIDTrim]
				if built.StartedAtMs == 0 {
					built.StartedAtMs = bgSummary.EarliestStartedAtMs
				}
			}
			byKey[key] = built
			continue
		}

		// Pure in-harness subagent without a separate daemon child session.
		key := "item:" + itemIDTrim
		if key == "item:" {
			continue
		}
		if _, exists := byKey[key]; !exists {
			built := buildActiveSubagentFromActivityItem(key, "", item)
			built.BackgroundWaiting = isBgWaiting
			if isBgWaiting && built.StartedAtMs == 0 {
				built.StartedAtMs = bgStartByItemID[itemIDTrim]
				if built.StartedAtMs == 0 {
					built.StartedAtMs = bgSummary.EarliestStartedAtMs
				}
			}
			byKey[key] = built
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
		if a.BackgroundWaiting != b.BackgroundWaiting {
			return !a.BackgroundWaiting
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

type latestTimelineTurn struct {
	turnID string
	minSeq uint64
	maxSeq uint64
}

func isParentTurnActiveForSubagentItem(
	parentTL *SessionTimeline,
	parentRunning bool,
	latestTurn latestTimelineTurn,
	item ActivityItem,
) bool {
	if !parentRunning {
		return false
	}
	if tid := strings.TrimSpace(item.TurnID); tid != "" {
		if parentTL != nil {
			if ts, ok := parentTL.Turns[tid]; ok && ts.Completed {
				return false
			}
		}
		if latestTurn.turnID != "" && tid != latestTurn.turnID {
			return false
		}
		return true
	}
	// Unkeyed (blank TurnID) item: settle it when its positive sequence strictly
	// predates the start of the active latest turn, or falls within an already-completed
	// latest turn.
	if item.Seq > 0 {
		if latestTurn.minSeq > 0 && item.Seq < latestTurn.minSeq {
			return false
		}
		if latestTurn.turnID != "" &&
			parentTL != nil &&
			parentTL.Turns[latestTurn.turnID].Completed &&
			latestTurn.maxSeq > 0 &&
			item.Seq <= latestTurn.maxSeq {
			return false
		}
	}
	return true
}

func resolveLatestTimelineTurn(tl *SessionTimeline) latestTimelineTurn {
	if tl == nil {
		return latestTimelineTurn{}
	}
	var bestSeq uint64
	bestTurnID := ""
	sequencedTurns := make(map[string]bool)
	minSeqByTurn := make(map[string]uint64)
	maxSeqByTurn := make(map[string]uint64)
	superseded := make(map[string]bool)
	sliceTails := make([]string, 0, 5)

	recordTurnSeq := func(tid string, seq uint64) {
		if tid == "" || seq == 0 {
			return
		}
		sequencedTurns[tid] = true
		if prev, ok := minSeqByTurn[tid]; !ok || seq < prev {
			minSeqByTurn[tid] = seq
		}
		if seq > maxSeqByTurn[tid] {
			maxSeqByTurn[tid] = seq
		}
	}

	isCompleted := func(tid string) bool {
		if tid == "" || len(tl.Turns) == 0 {
			return false
		}
		return tl.Turns[tid].Completed
	}

	mergeSlice := func(sliceBestSeq uint64, sliceBestTurn, sliceTail string, sliceTurns []string) {
		if sliceBestSeq > 0 && sliceBestTurn != "" {
			if sliceBestSeq > bestSeq {
				bestSeq = sliceBestSeq
				bestTurnID = sliceBestTurn
			} else if sliceBestSeq == bestSeq && sliceBestTurn != bestTurnID {
				if isCompleted(bestTurnID) && !isCompleted(sliceBestTurn) {
					bestTurnID = sliceBestTurn
				}
			}
		}
		if sliceTail != "" {
			for _, tid := range sliceTurns {
				if tid != "" && tid != sliceTail {
					superseded[tid] = true
				}
			}
			sliceTails = append(sliceTails, sliceTail)
		}
	}

	if len(tl.Messages) > 0 {
		var sBestSeq uint64
		sBestTurn := ""
		sTail := ""
		sTurns := make([]string, 0, len(tl.Messages))
		for _, m := range tl.Messages {
			tid := strings.TrimSpace(m.TurnID)
			if tid == "" {
				continue
			}
			sTail = tid
			sTurns = append(sTurns, tid)
			recordTurnSeq(tid, m.Seq)
			recordTurnSeq(tid, m.LastSeq)
			seq := max(m.Seq, m.LastSeq)
			if seq > 0 && seq >= sBestSeq {
				sBestSeq = seq
				sBestTurn = tid
			}
		}
		mergeSlice(sBestSeq, sBestTurn, sTail, sTurns)
	}

	if len(tl.Thoughts) > 0 {
		var sBestSeq uint64
		sBestTurn := ""
		sTail := ""
		sTurns := make([]string, 0, len(tl.Thoughts))
		for _, th := range tl.Thoughts {
			tid := strings.TrimSpace(th.TurnID)
			if tid == "" {
				continue
			}
			sTail = tid
			sTurns = append(sTurns, tid)
			recordTurnSeq(tid, th.Seq)
			recordTurnSeq(tid, th.LastSeq)
			if seq := max(th.Seq, th.LastSeq); seq > 0 && seq >= sBestSeq {
				sBestSeq = seq
				sBestTurn = tid
			}
		}
		mergeSlice(sBestSeq, sBestTurn, sTail, sTurns)
	}

	if len(tl.ToolCalls) > 0 {
		var sBestSeq uint64
		sBestTurn := ""
		sTail := ""
		sTurns := make([]string, 0, len(tl.ToolCalls))
		for _, tc := range tl.ToolCalls {
			tid := strings.TrimSpace(tc.TurnID)
			if tid == "" {
				continue
			}
			sTail = tid
			sTurns = append(sTurns, tid)
			recordTurnSeq(tid, tc.Seq)
			recordTurnSeq(tid, tc.LastSeq)
			if seq := max(tc.Seq, tc.LastSeq); seq > 0 && seq >= sBestSeq {
				sBestSeq = seq
				sBestTurn = tid
			}
		}
		mergeSlice(sBestSeq, sBestTurn, sTail, sTurns)
	}

	if len(tl.WorkLog) > 0 {
		var sBestSeq uint64
		sBestTurn := ""
		sTail := ""
		sTurns := make([]string, 0, len(tl.WorkLog))
		for _, wl := range tl.WorkLog {
			tid := strings.TrimSpace(wl.TurnID)
			if tid == "" {
				continue
			}
			sTail = tid
			sTurns = append(sTurns, tid)
			if wl.Seq > 0 {
				recordTurnSeq(tid, wl.Seq)
				if wl.Seq >= sBestSeq {
					sBestSeq = wl.Seq
					sBestTurn = tid
				}
			}
		}
		mergeSlice(sBestSeq, sBestTurn, sTail, sTurns)
	}

	if tl.ActivitySummary != nil && len(tl.ActivitySummary.Items) > 0 {
		var sBestSeq uint64
		sBestTurn := ""
		sTail := ""
		sTurns := make([]string, 0, len(tl.ActivitySummary.Items))
		for _, it := range tl.ActivitySummary.Items {
			tid := strings.TrimSpace(it.TurnID)
			if tid == "" {
				continue
			}
			sTail = tid
			sTurns = append(sTurns, tid)
			if it.Seq > 0 {
				recordTurnSeq(tid, it.Seq)
				if it.Seq >= sBestSeq {
					sBestSeq = it.Seq
					sBestTurn = tid
				}
			}
		}
		mergeSlice(sBestSeq, sBestTurn, sTail, sTurns)
	}

	tailTurnID := ""
	for _, tail := range sliceTails {
		if superseded[tail] {
			continue
		}
		if tailTurnID != "" && !isCompleted(tailTurnID) && isCompleted(tail) {
			continue
		}
		tailTurnID = tail
	}
	if tailTurnID == "" && len(sliceTails) > 0 {
		tailTurnID = sliceTails[len(sliceTails)-1]
	}

	resolved := bestTurnID
	if bestSeq == 0 {
		resolved = tailTurnID
	} else if tailTurnID != "" && tailTurnID != bestTurnID && !sequencedTurns[tailTurnID] && !isCompleted(tailTurnID) {
		if superseded[bestTurnID] || isCompleted(bestTurnID) {
			resolved = tailTurnID
		}
	}
	return latestTimelineTurn{
		turnID: resolved,
		minSeq: minSeqByTurn[resolved],
		maxSeq: maxSeqByTurn[resolved],
	}
}

func isTimelineSubagentItemActive(item ActivityItem, turnActive bool) bool {
	if item.Category != ActivityCategorySubagent {
		return false
	}
	if item.Collab != nil {
		switch strings.ToLower(strings.TrimSpace(item.Collab.Phase)) {
		case "reported", "failed":
			return false
		case "pending", "working", "dispatched":
			return turnActive
		}
	}
	return turnActive && item.Active && IsActivityStatusActive(item.Status)
}

// ResolveBackgroundWaitingDispatchedIDs returns the set of ActivityItem IDs for
// in-harness dispatched subagents that should display as calmly running in the
// background while the parent turn is idle and the adapter is watching for wakeups.
// When structured BackgroundActivities are present, entries are matched strictly by
// SourceToolID / ChildSessionID / ID across all turns (zero guessing). Only when
// interacting with legacy integer-only payloads does it fall back to the latest
// turn containing dispatched subagents, capped at sess.BackgroundSubagents.
func ResolveBackgroundWaitingDispatchedIDs(sess protocol.Session, items []ActivityItem) map[string]bool {
	return resolveBackgroundWaitingDispatchedIDs(sess, true, items)
}

// ResolveBackgroundWaitingActivities returns a map from ActivityItem ID to its
// matched structured BackgroundActivity (for exact elapsed wait timers on colleague cards).
func ResolveBackgroundWaitingActivities(sess protocol.Session, items []ActivityItem) map[string]protocol.BackgroundActivity {
	if sess.Archived || sess.Status == protocol.SessionStopped || sess.Status == protocol.SessionError || len(items) == 0 {
		return nil
	}
	sum := ResolveBackgroundActivitySummary(sess)
	if !sum.Active || len(sum.Items) == 0 {
		return nil
	}
	var out map[string]protocol.BackgroundActivity
	for _, it := range items {
		if it.Category != ActivityCategorySubagent {
			continue
		}
		id := strings.TrimSpace(it.ID)
		if id == "" {
			continue
		}
		matched, ok := matchSubagentBackgroundActivity(sum, it)
		if !ok {
			continue
		}
		if out == nil {
			out = make(map[string]protocol.BackgroundActivity)
		}
		out[id] = matched
	}
	return out
}

func resolveBackgroundWaitingStartTimes(sess protocol.Session, items []ActivityItem) map[string]int64 {
	matched := ResolveBackgroundWaitingActivities(sess, items)
	if len(matched) == 0 {
		return nil
	}
	out := make(map[string]int64, len(matched))
	for id, bg := range matched {
		if bg.StartedAtMs > 0 {
			out[id] = bg.StartedAtMs
		}
	}
	return out
}

func matchSubagentBackgroundActivity(sum BackgroundActivitySummary, it ActivityItem) (protocol.BackgroundActivity, bool) {
	id := strings.TrimSpace(it.ID)
	if id != "" {
		if bg, ok := sum.SubagentByToolID[id]; ok {
			return bg, true
		}
	}
	if it.Collab != nil {
		if cid := strings.TrimSpace(it.Collab.ChildSessionID); cid != "" {
			if bg, ok := sum.SubagentByChildID[cid]; ok {
				return bg, true
			}
		}
	}
	for _, bg := range sum.Items {
		if !bg.Kind.IsSubagentKind() {
			continue
		}
		if id != "" && strings.TrimSpace(bg.ID) == id {
			return bg, true
		}
	}
	return protocol.BackgroundActivity{}, false
}

func resolveBackgroundWaitingDispatchedIDs(sess protocol.Session, eligible bool, items []ActivityItem) map[string]bool {
	if !eligible || sess.Archived || sess.Status == protocol.SessionStopped || sess.Status == protocol.SessionError {
		return nil
	}
	if len(items) == 0 {
		return nil
	}
	sum := ResolveBackgroundActivitySummary(sess)
	if len(sum.Items) > 0 {
		hasSubagentItems := false
		for _, bg := range sum.Items {
			if bg.Kind.IsSubagentKind() {
				hasSubagentItems = true
				break
			}
		}
		if hasSubagentItems {
			var out map[string]bool
			for _, it := range items {
				if it.Category != ActivityCategorySubagent || it.Collab == nil {
					continue
				}
				phase := strings.ToLower(strings.TrimSpace(it.Collab.Phase))
				if phase == "reported" || phase == "failed" {
					continue
				}
				id := strings.TrimSpace(it.ID)
				if id == "" {
					continue
				}
				if _, ok := matchSubagentBackgroundActivity(sum, it); ok {
					if out == nil {
						out = make(map[string]bool)
					}
					out[id] = true
				}
			}
			if len(out) > 0 {
				return out
			}
			// If structured subagent items exist without matching IDs (e.g. send_message
			// wakeup referencing an earlier card whose launch ID differs), fall through
			// only when BackgroundSubagents > 0 to avoid stranding legacy cards.
			if sess.BackgroundSubagents <= 0 {
				return nil
			}
		} else if sess.BackgroundSubagents <= 0 {
			return nil
		}
	}
	limit := sess.BackgroundSubagents
	if limit <= 0 {
		return nil
	}

	type dispCand struct {
		id     string
		turnID string
		seq    uint64
		idx    int
	}
	var cands []dispCand
	turnMaxSeq := make(map[string]uint64)
	turnMaxIdx := make(map[string]int)
	for idx, it := range items {
		if it.Category != ActivityCategorySubagent || it.Collab == nil {
			continue
		}
		if strings.ToLower(strings.TrimSpace(it.Collab.Phase)) != "dispatched" {
			continue
		}
		id := strings.TrimSpace(it.ID)
		if id == "" {
			continue
		}
		tid := strings.TrimSpace(it.TurnID)
		cands = append(cands, dispCand{id: id, turnID: tid, seq: it.Seq, idx: idx})
		if it.Seq > turnMaxSeq[tid] {
			turnMaxSeq[tid] = it.Seq
		}
		if idx > turnMaxIdx[tid] {
			turnMaxIdx[tid] = idx
		}
	}
	if len(cands) == 0 {
		return nil
	}

	bestTurn := cands[0].turnID
	for _, c := range cands[1:] {
		if c.turnID == bestTurn {
			continue
		}
		cs, bs := turnMaxSeq[c.turnID], turnMaxSeq[bestTurn]
		if cs > bs || (cs == bs && turnMaxIdx[c.turnID] > turnMaxIdx[bestTurn]) {
			bestTurn = c.turnID
		}
	}

	filtered := cands[:0]
	for _, c := range cands {
		if c.turnID == bestTurn {
			filtered = append(filtered, c)
		}
	}
	sort.Slice(filtered, func(i, j int) bool {
		if filtered[i].seq != filtered[j].seq {
			return filtered[i].seq > filtered[j].seq
		}
		return filtered[i].idx > filtered[j].idx
	})
	if len(filtered) > limit {
		filtered = filtered[:limit]
	}
	out := make(map[string]bool, len(filtered))
	for _, c := range filtered {
		out[c.id] = true
	}
	return out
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
