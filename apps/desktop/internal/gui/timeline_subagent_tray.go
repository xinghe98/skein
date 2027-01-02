package gui

import (
	"fmt"
	"hash/fnv"
	"math"
	"sort"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/apps/desktop/locales"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	subagentTrayApprovalPulsePeriodSec = 1.8
	subagentTrayApprovalStaticPhase    = math.Pi / 2.0
)

func isThreadSettledForSubagent(th *threadItem) bool {
	if th == nil {
		return false
	}
	if th.Archived {
		return true
	}
	if th.PendingApproval != nil || th.Status == protocol.SessionWaitingApproval {
		return false
	}
	return !isThreadRunningItem(th)
}

func isDesktopTimelineSubagentItemActive(item client.ActivityItem, turnActive bool) bool {
	if item.Category != client.ActivityCategorySubagent {
		return false
	}
	if item.Collab != nil {
		switch strings.ToLower(strings.TrimSpace(item.Collab.Phase)) {
		case "reported", "failed", "pending":
			return false
		case "working":
			return true
		case "dispatched":
			return turnActive
		}
	}
	return item.Active && client.NormalizeActivityStatus(item.Status) == "running"
}

func firstNonEmptyDesktopStr(vals ...string) string {
	for _, v := range vals {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}

func activeSubagentItemFromActivity(key, childSessionID string, item client.ActivityItem) client.ActiveSubagentItem {
	out := client.ActiveSubagentItem{
		ID:             key,
		ChildSessionID: childSessionID,
		SourceItemID:   item.ID,
		Title:          strings.TrimSpace(item.Title),
	}
	if !item.StartedAt.IsZero() {
		out.StartedAtMs = item.StartedAt.UnixMilli()
	}
	if !item.UpdatedAt.IsZero() {
		out.UpdatedAtMs = item.UpdatedAt.UnixMilli()
	} else {
		out.UpdatedAtMs = out.StartedAtMs
	}
	if item.Collab != nil {
		out.Title = firstNonEmptyDesktopStr(item.Collab.DisplayName, item.Title, item.Collab.Role)
		out.Harness = item.Collab.Harness
		out.Model = firstNonEmptyDesktopStr(item.Collab.ModelDisplay, item.Collab.ModelRaw)
		out.ReasoningEffort = strings.TrimSpace(item.Collab.Effort)
		out.Role = strings.TrimSpace(item.Collab.Role)
		out.Ephemeral = item.Collab.Ephemeral
		out.ActivityDetail = client.NormalizeComposerDraftText(firstNonEmptyDesktopStr(item.Collab.Summary, item.Summary), 72)
	} else {
		out.ActivityDetail = client.NormalizeComposerDraftText(item.Summary, 72)
	}
	if out.Title == "" {
		out.Title = childSessionID
	}
	return out
}

func activeSubagentItemFromThread(child *threadItem) client.ActiveSubagentItem {
	waiting := child.PendingApproval != nil || child.Status == protocol.SessionWaitingApproval
	apprCount := 0
	if waiting {
		apprCount = 1
	}
	title := strings.TrimSpace(child.Title)
	if title == "" {
		title = strings.TrimSpace(child.Role)
	}
	if title == "" {
		title = child.ID
	}
	startedAtMs := int64(0)
	if !child.CreatedAt.IsZero() {
		startedAtMs = child.CreatedAt.UnixMilli()
	}
	updatedAtMs := startedAtMs
	if !child.UpdatedAt.IsZero() {
		updatedAtMs = child.UpdatedAt.UnixMilli()
	}
	detail := ""
	if child.PeerPresence != nil {
		detail = client.NormalizeComposerDraftText(
			firstNonEmptyDesktopStr(child.PeerPresence.CurrentIntent, child.PeerPresence.ActiveTool),
			72,
		)
	}
	return client.ActiveSubagentItem{
		ID:                   "sess:" + child.ID,
		ChildSessionID:       child.ID,
		HostID:               strings.TrimSpace(child.HostID),
		Title:                title,
		Harness:              child.effectiveLastTurnHarness(),
		Model:                strings.TrimSpace(child.ModelLabel),
		ReasoningEffort:      strings.TrimSpace(child.ReasoningEffort),
		Role:                 strings.TrimSpace(child.Role),
		Ephemeral:            child.Ephemeral,
		WaitingApproval:      waiting,
		PendingApprovalCount: apprCount,
		ActivityDetail:       detail,
		StartedAtMs:          startedAtMs,
		UpdatedAtMs:          updatedAtMs,
	}
}

func enrichActiveSubagentFromActivity(dst *client.ActiveSubagentItem, item client.ActivityItem) {
	if dst == nil {
		return
	}
	if item.ID != "" && (dst.SourceItemID == "" || item.Active) {
		dst.SourceItemID = item.ID
	}
	if item.Collab == nil {
		if dst.ActivityDetail == "" {
			dst.ActivityDetail = client.NormalizeComposerDraftText(item.Summary, 72)
		}
		return
	}
	if dst.Harness == "" && item.Collab.Harness != "" {
		dst.Harness = item.Collab.Harness
	}
	if dst.Model == "" {
		dst.Model = firstNonEmptyDesktopStr(item.Collab.ModelDisplay, item.Collab.ModelRaw)
	}
	if dst.ReasoningEffort == "" {
		dst.ReasoningEffort = strings.TrimSpace(item.Collab.Effort)
	}
	if dst.Role == "" {
		dst.Role = strings.TrimSpace(item.Collab.Role)
	}
	if (dst.Title == "" || dst.Title == dst.ChildSessionID) && strings.TrimSpace(item.Collab.DisplayName) != "" {
		dst.Title = strings.TrimSpace(item.Collab.DisplayName)
	}
	if dst.ActivityDetail == "" {
		if n := len(item.Collab.Updates); n > 0 {
			if u := strings.TrimSpace(item.Collab.Updates[n-1].Text); u != "" {
				dst.ActivityDetail = client.NormalizeComposerDraftText(u, 72)
			}
		}
		if dst.ActivityDetail == "" {
			sum := strings.TrimSpace(item.Collab.Summary)
			if sum != "" && !strings.EqualFold(sum, strings.TrimSpace(dst.Title)) {
				dst.ActivityDetail = client.NormalizeComposerDraftText(sum, 72)
			}
		}
	}
}

func sortActiveSubagentItems(items []client.ActiveSubagentItem) {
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
}

func activeSubagentItemsEqual(a, b []client.ActiveSubagentItem) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func activeSubagentsByParentEqual(a, b map[string][]client.ActiveSubagentItem) bool {
	if len(a) != len(b) {
		return false
	}
	for k, va := range a {
		vb, ok := b[k]
		if !ok || !activeSubagentItemsEqual(va, vb) {
			return false
		}
	}
	return true
}

// mergeDeltaOmittedActiveSubagents carries forward detail/source-item metadata and
// pure in-harness subagents whose timelines were omitted from an incremental SnapshotDelta.
// It never resurrects child sessions that have settled or vanished from snap.Sessions.
func mergeDeltaOmittedActiveSubagents(
	next map[string][]client.ActiveSubagentItem,
	prev map[string][]client.ActiveSubagentItem,
	snap client.StateSnapshot,
) {
	if len(prev) == 0 {
		return
	}
	for pid, prevItems := range prev {
		if len(prevItems) == 0 {
			continue
		}
		if parentSess, ok := snap.Sessions[pid]; ok && parentSess.Archived {
			continue
		}
		prevByID := make(map[string]client.ActiveSubagentItem, len(prevItems))
		for _, it := range prevItems {
			prevByID[it.ID] = it
		}
		nextItems := next[pid]
		nextIDs := make(map[string]bool, len(nextItems))
		for i := range nextItems {
			it := &nextItems[i]
			nextIDs[it.ID] = true
			prevIt, existed := prevByID[it.ID]
			if !existed {
				continue
			}
			if it.ChildSessionID != "" && snap.Timelines[it.ChildSessionID] == nil {
				if it.ActivityDetail == "" {
					it.ActivityDetail = prevIt.ActivityDetail
				}
			}
			if snap.Timelines[pid] == nil {
				if it.SourceItemID == "" {
					it.SourceItemID = prevIt.SourceItemID
				}
				if it.Model == "" {
					it.Model = prevIt.Model
				}
				if it.ReasoningEffort == "" {
					it.ReasoningEffort = prevIt.ReasoningEffort
				}
				if it.Role == "" {
					it.Role = prevIt.Role
				}
				if it.Harness == "" {
					it.Harness = prevIt.Harness
				}
				if (it.Title == "" || it.Title == it.ChildSessionID) && prevIt.Title != "" {
					it.Title = prevIt.Title
				}
			}
		}
		// If parent timeline did not change in this delta, carry forward pure in-harness
		// subagent entries (no child session) so delta sync never flickers them away.
		if snap.Timelines[pid] == nil {
			if _, parentExists := snap.Sessions[pid]; parentExists {
				added := false
				for _, prevIt := range prevItems {
					if prevIt.ChildSessionID != "" || nextIDs[prevIt.ID] {
						continue
					}
					nextItems = append(nextItems, prevIt)
					nextIDs[prevIt.ID] = true
					added = true
				}
				if added {
					sortActiveSubagentItems(nextItems)
				}
			}
		}
		if len(nextItems) > 0 {
			next[pid] = nextItems
		}
	}
}

func (app *App) activeSubagentsForThread(th *threadItem) []client.ActiveSubagentItem {
	if app == nil || th == nil || th.Archived || strings.TrimSpace(th.ID) == "" {
		return nil
	}

	settledChildIDs := make(map[string]bool)
	activeChildThreads := make(map[string]*threadItem)
	classifyChild := func(child *threadItem) {
		if child == nil || strings.TrimSpace(child.ID) == "" || child.ID == th.ID {
			return
		}
		if isThreadSettledForSubagent(child) {
			settledChildIDs[child.ID] = true
			return
		}
		if strings.TrimSpace(child.ParentSessionID) == th.ID {
			activeChildThreads[child.ID] = child
		}
	}

	for _, eph := range app.ephemeralThreads {
		classifyChild(eph)
	}
	if app.viewingEphemeralThread != nil {
		classifyChild(app.viewingEphemeralThread)
	}
	if pg := app.projectByID(th.ProjectID); pg != nil {
		for _, cand := range pg.Threads {
			if cand != nil && strings.TrimSpace(cand.ParentSessionID) == th.ID {
				classifyChild(cand)
			}
		}
	}

	checkChildSettled := func(cid string) bool {
		if settledChildIDs[cid] {
			return true
		}
		if _, isActive := activeChildThreads[cid]; isActive {
			return false
		}
		if cand := app.threadByID(cid); cand != nil {
			if isThreadSettledForSubagent(cand) {
				settledChildIDs[cid] = true
				return true
			}
		}
		return false
	}

	byKey := make(map[string]client.ActiveSubagentItem)
	bgWaitingIDs := threadBackgroundWaitingIDs(th)
	threadRunning := isThreadRunningItem(th)

	// 1. Live pool-projected active subagents for this parent.
	if app.activeSubagentsByParent != nil {
		for _, it := range app.activeSubagentsByParent[th.ID] {
			if it.BackgroundWaiting && (th.BackgroundSubagents <= 0 || threadRunning) {
				continue
			}
			cid := strings.TrimSpace(it.ChildSessionID)
			if cid != "" && checkChildSettled(cid) {
				continue
			}
			key := strings.TrimSpace(it.ID)
			if key == "" {
				if cid != "" {
					key = "sess:" + cid
				} else if it.SourceItemID != "" {
					key = "item:" + it.SourceItemID
				} else {
					continue
				}
				it.ID = key
			}
			byKey[key] = it
		}
	}

	// 2. Active child threads (ephemeral or persistent) directly present in desktop state.
	for cid, child := range activeChildThreads {
		key := "sess:" + cid
		if existing, ok := byKey[key]; ok {
			if child.PendingApproval != nil || child.Status == protocol.SessionWaitingApproval {
				existing.WaitingApproval = true
				if existing.PendingApprovalCount == 0 {
					existing.PendingApprovalCount = 1
				}
			}
			byKey[key] = existing
			continue
		}
		byKey[key] = activeSubagentItemFromThread(child)
	}

	// 3. Scan parent timeline messages for in-harness subagents & metadata enrichment.
	for _, m := range th.Messages {
		if m == nil || m.Role != protocol.RoleAssistant {
			continue
		}
		if m.Activity.HasActivity() && m.Activity.SubagentCount == 0 {
			continue
		}
		sum := resolveMessageActivity(m)
		if len(sum.Items) == 0 {
			continue
		}
		turnActive := !m.Done || m.ThoughtStreaming
		for _, item := range sum.Items {
			if item.Category != client.ActivityCategorySubagent {
				continue
			}
			isBgWaiting := !turnActive && bgWaitingIDs[strings.TrimSpace(item.ID)]
			cid := ""
			if item.Collab != nil {
				cid = strings.TrimSpace(item.Collab.ChildSessionID)
			}
			if cid != "" {
				key := "sess:" + cid
				if existing, ok := byKey[key]; ok {
					enrichActiveSubagentFromActivity(&existing, item)
					byKey[key] = existing
					continue
				}
				if checkChildSettled(cid) {
					continue
				}
				if !isDesktopTimelineSubagentItemActive(item, turnActive) && !isBgWaiting {
					continue
				}
				built := activeSubagentItemFromActivity(key, cid, item)
				built.BackgroundWaiting = isBgWaiting
				byKey[key] = built
				continue
			}
			if !isDesktopTimelineSubagentItemActive(item, turnActive) && !isBgWaiting {
				continue
			}
			key := "item:" + strings.TrimSpace(item.ID)
			if key == "item:" {
				continue
			}
			if _, exists := byKey[key]; !exists {
				built := activeSubagentItemFromActivity(key, "", item)
				built.BackgroundWaiting = isBgWaiting
				byKey[key] = built
			}
		}
	}

	if len(byKey) == 0 {
		return nil
	}
	items := make([]client.ActiveSubagentItem, 0, len(byKey))
	for _, it := range byKey {
		items = append(items, it)
	}
	sortActiveSubagentItems(items)
	return items
}

func (app *App) shouldShowSubagentTray(th *threadItem) bool {
	return len(app.activeSubagentsForThread(th)) > 0 || threadHasBackgroundActivity(th)
}

func (app *App) parentSubagentRollup(th *threadItem) client.ParentActiveSubagentRollup {
	items := app.activeSubagentsForThread(th)
	if len(items) == 0 {
		return client.ParentActiveSubagentRollup{}
	}
	r := client.ParentActiveSubagentRollup{Count: len(items)}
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

func (app *App) threadNeedsAttention(th *threadItem) bool {
	if th == nil {
		return false
	}
	return th.NeedsAttention() || app.parentSubagentRollup(th).WaitingApproval
}

func (app *App) canInspectChildSubagent(childSessionID string) bool {
	if app == nil {
		return false
	}
	cid := strings.TrimSpace(childSessionID)
	if cid == "" {
		return false
	}
	if app.ephemeralThreads != nil {
		if eph, ok := app.ephemeralThreads[cid]; ok && eph != nil {
			return true
		}
	}
	if app.viewingEphemeralThread != nil && app.viewingEphemeralThread.ID == cid {
		return true
	}
	if th := app.threadByID(cid); th != nil && !th.Archived {
		return true
	}
	return false
}

func (app *App) openChildSubagentThread(childSessionID string) bool {
	if app == nil {
		return false
	}
	cid := strings.TrimSpace(childSessionID)
	if cid == "" {
		return false
	}
	if th := app.threadByID(cid); th != nil && !th.Ephemeral {
		app.selectActiveThread(th)
		return true
	}
	var eph *threadItem
	if app.ephemeralThreads != nil {
		eph = app.ephemeralThreads[cid]
	}
	if eph == nil && app.viewingEphemeralThread != nil && app.viewingEphemeralThread.ID == cid {
		eph = app.viewingEphemeralThread
	}
	if eph == nil {
		return false
	}

	app.saveCurrentComposerDraft()
	app.draftProjectMode = false
	app.draftProjectExplicit = false
	app.viewingArchivedThread = nil
	app.viewingEphemeralThread = eph
	app.subagentTrayExpanded = false
	app.activeThreadID = eph.ID
	app.syncActiveThreadIDSig()

	if eph.ProjectID != "" {
		app.selectedProjectID = eph.ProjectID
		for pi, pg := range app.projects {
			if pg != nil && pg.ID == eph.ProjectID {
				app.selectedProjIdx = pi
				if !pg.IsGit() {
					app.clearDiffPanelState()
				}
				app.applyDefaultRightTabForProject(pg)
				break
			}
		}
	}
	if len(eph.Messages) > 0 {
		app.setFocusedMsgIdx(len(eph.Messages) - 1)
	} else {
		app.setFocusedMsgIdx(-1)
	}
	app.syncFocusToViewport = false
	app.focusedCodeMsgIdx = -1
	app.focusedCodeIdx = -1
	app.timelineVisualMsgIdx = -1
	app.timelineVisualCtrl = nil
	app.resetTimelineViewportForSwitch(true)
	app.timelineSearchOpen = false
	app.timelineSearchFocusPending = false
	app.timelineSearchWasFocused = false
	app.timelineSearchConfirmed = ""
	app.timelineSearchMatchIdx = 0
	ensureString(&app.timelineSearchQuery).Set("")
	ensureBool(&app.commitPopoverOpen).Set(false)
	ensureString(&app.commitMsgDraft).Set("")
	ensureBool(&app.accessPopoverOpen).Set(false)
	ensureBool(&app.wherePopoverOpen).Set(false)
	ensureBool(&app.modelPickerOpen).Set(false)

	if app.vim != nil {
		app.vim.SetActiveTarget(eph.ID)
	}
	app.syncActiveThreadPanelsFromPool(eph)
	app.captureMarkdownImageScopeSnapshot()
	app.clearThreadHydrateBackoff(eph.ID)
	app.ensureThreadTimelineHydrated(eph)
	app.loadComposerDraftForCurrentContext()

	app.notifyShell()
	app.notifySidebar()
	app.notifyTimelineList()
	app.notifyTimeline()
	app.notifyComposer()
	app.notifyOverlay()
	app.notifyDiff()
	app.notifyPlan()
	app.notifyOffice()
	app.notifyVim()
	return true
}

func (app *App) returnFromEphemeralThread() {
	if app == nil || app.viewingEphemeralThread == nil {
		return
	}
	parentID := strings.TrimSpace(app.viewingEphemeralThread.ParentSessionID)
	if parentID != "" {
		if parent := app.threadByID(parentID); parent != nil && !parent.Ephemeral {
			app.selectActiveThread(parent)
			return
		}
	}
	app.viewingEphemeralThread = nil
	app.subagentTrayExpanded = false
	if len(app.flatThreads) > 0 {
		app.selectActiveThread(app.flatThreads[0])
		return
	}
	app.activeThreadID = ""
	app.syncActiveThreadIDSig()
	app.notifyWorkspace()
	app.notifyOverlay()
}

func (app *App) locateSubagentInTimeline(th *threadItem, sourceItemID string, childSessionID string) bool {
	if app == nil || th == nil || len(th.Messages) == 0 {
		return false
	}
	wantItemID := strings.TrimSpace(sourceItemID)
	wantChildID := strings.TrimSpace(childSessionID)
	if wantItemID == "" && wantChildID == "" {
		return false
	}
	for i := len(th.Messages) - 1; i >= 0; i-- {
		m := th.Messages[i]
		if m == nil {
			continue
		}
		sum := resolveMessageActivity(m)
		if len(sum.Items) == 0 {
			continue
		}
		var subagents []client.ActivityItem
		for _, it := range sum.Items {
			if it.Category == client.ActivityCategorySubagent {
				subagents = append(subagents, it)
			}
		}
		if len(subagents) == 0 {
			continue
		}
		matchedIdx := -1
		for j := len(subagents) - 1; j >= 0; j-- {
			it := subagents[j]
			if wantItemID != "" && it.ID == wantItemID {
				matchedIdx = j
				break
			}
			if wantChildID != "" && it.Collab != nil && strings.TrimSpace(it.Collab.ChildSessionID) == wantChildID {
				matchedIdx = j
				break
			}
		}
		if matchedIdx < 0 {
			continue
		}
		foldKey := m.toolFoldKey()
		if app.activityItemExpanded == nil {
			app.activityItemExpanded = make(map[string]bool)
		}
		for _, sib := range subagents {
			delete(app.activityItemExpanded, activityDetailKey(foldKey, sib.ID))
		}
		if matchedIdx >= colleagueVisibleLimit {
			app.activityItemExpanded[foldKey+"|subagents-more"] = true
		}
		app.activityItemExpanded[activityDetailKey(foldKey, subagents[matchedIdx].ID)] = true

		app.setFocusedMsgIdx(i)
		app.syncFocusToViewport = false
		app.timelinePinToLatest = false
		app.timelineProgrammaticScroll = true
		app.timelineScrollDetached = true
		app.timelineList.HoldPlace()
		app.timelineList.ScrollTo(app.timelineFirstRowForMsgIdx(i), style.Center)
		app.notifyTimeline()
		return true
	}
	return false
}

func drawSubagentApprovalPulseDot(p *ui.Painter, r ui.Rect, col style.Color, animate, reduceMotion bool) {
	if r.W <= 2 || r.H <= 2 {
		return
	}
	col = resolvePainterColor(p, col)
	phase := activityLoaderFramePhase(p, subagentTrayApprovalPulsePeriodSec, subagentTrayApprovalStaticPhase, animate, reduceMotion, false)
	wave := float32(0.5 + 0.5*math.Sin(phase))

	cx := r.X + r.W*0.5
	cy := r.Y + r.H*0.5
	dim := min(r.W, r.H)
	haloD := min(dim-1, float32(8.0)+wave*3.2)
	p.Fill(
		ui.Rect{X: cx - haloD*0.5, Y: cy - haloD*0.5, W: haloD, H: haloD},
		col.Alpha(0.18+0.18*wave),
		haloD*0.5,
	)
	dotD := min(float32(6.5), dim*0.52)
	p.Fill(
		ui.Rect{X: cx - dotD*0.5, Y: cy - dotD*0.5, W: dotD, H: dotD},
		col.Alpha(0.95),
		dotD*0.5,
	)
}

func distinctActiveSubagentHarnesses(items []client.ActiveSubagentItem, maxCount int) []protocol.HarnessKind {
	if len(items) == 0 || maxCount <= 0 {
		return nil
	}
	seen := make(map[protocol.HarnessKind]bool, maxCount)
	out := make([]protocol.HarnessKind, 0, min(len(items), maxCount))
	for _, it := range items {
		hk := client.CanonicalHarnessKind(it.Harness)
		if hk == "" || seen[hk] {
			continue
		}
		seen[hk] = true
		out = append(out, hk)
		if len(out) >= maxCount {
			break
		}
	}
	return out
}

func allSubagentsBackgroundOnly(items []client.ActiveSubagentItem) bool {
	if len(items) == 0 {
		return false
	}
	for _, it := range items {
		if it.WaitingApproval || !it.BackgroundWaiting {
			return false
		}
	}
	return true
}

func formatBackgroundToolsTraySummary(m locales.Messages, count int) string {
	if count <= 0 {
		return ""
	}
	if count == 1 {
		return m.BgToolsTraySingle()
	}
	return m.BgToolsTrayMany(count)
}

func formatBackgroundTraySummary(app *App, th *threadItem, items []client.ActiveSubagentItem) (summary string, waitingCount int, bgOnly bool) {
	if len(items) > 0 {
		summary, waitingCount = formatSubagentTraySummary(app, items)
		return summary, waitingCount, waitingCount == 0 && allSubagentsBackgroundOnly(items)
	}
	if !threadHasBackgroundActivity(th) {
		return "", 0, false
	}
	m := app.msgs()
	if th.BackgroundSubagents > 0 {
		return m.SidebarSubagentRunningBadge(th.BackgroundSubagents), 0, true
	}
	return formatBackgroundToolsTraySummary(m, th.BackgroundTools), 0, true
}

func formatSubagentTraySummary(app *App, items []client.ActiveSubagentItem) (summary string, waitingCount int) {
	if len(items) == 0 {
		return "", 0
	}
	m := app.msgs()
	for _, it := range items {
		if it.WaitingApproval {
			waitingCount++
		}
	}
	firstTitle := strings.TrimSpace(items[0].Title)
	if firstTitle == "" {
		firstTitle = items[0].ChildSessionID
	}
	switch {
	case waitingCount > 0 && len(items) == 1:
		return m.SubagentTrayApprovalSingle(firstTitle), waitingCount
	case waitingCount > 0:
		return m.SubagentTrayApprovalMany(len(items), waitingCount), waitingCount
	case allSubagentsBackgroundOnly(items) && len(items) == 1:
		return m.SubagentTrayBackgroundSingle(firstTitle), 0
	case allSubagentsBackgroundOnly(items):
		return m.SubagentTrayBackgroundMany(len(items), firstTitle), 0
	case len(items) == 1:
		return m.SubagentTrayRunningSingle(firstTitle), 0
	default:
		return m.SubagentTrayRunningMany(len(items), firstTitle), 0
	}
}

func formatSubagentTrayDetailLine(it client.ActiveSubagentItem) string {
	var parts []string
	if model := strings.TrimSpace(it.Model); model != "" {
		if effort := strings.TrimSpace(it.ReasoningEffort); effort != "" {
			parts = append(parts, model+" · "+effort)
		} else {
			parts = append(parts, model)
		}
	} else if effort := strings.TrimSpace(it.ReasoningEffort); effort != "" {
		parts = append(parts, effort)
	}
	if detail := strings.TrimSpace(it.ActivityDetail); detail != "" {
		parts = append(parts, detail)
	}
	return strings.Join(parts, " · ")
}

func (app *App) activeSubagentsTraySignature(th *threadItem, items []client.ActiveSubagentItem) uint64 {
	bgSub := 0
	bgTools := 0
	canStop := false
	running := false
	if th != nil {
		bgSub = th.BackgroundSubagents
		bgTools = th.BackgroundTools
		canStop = th.Capabilities.SupportsCancel
		running = isThreadRunningItem(th)
	}
	if len(items) == 0 && (th == nil || !threadHasBackgroundActivity(th)) {
		return 0
	}
	h := fnv.New64a()
	writeStr := func(v string) {
		_, _ = h.Write([]byte(v))
		_, _ = h.Write([]byte{0})
	}
	writeStr(fmt.Sprintf("bg:%d|%d|%t|%t", bgSub, bgTools, canStop, running))
	if th != nil {
		for _, bg := range th.BackgroundActivities {
			writeStr(fmt.Sprintf("bga:%s|%s|%s|%s|%s|%d", bg.ID, bg.Kind, bg.Title, bg.SourceToolID, bg.ChildSessionID, bg.StartedAtMs))
		}
	}
	for _, it := range items {
		writeStr(it.ID)
		writeStr(it.ChildSessionID)
		writeStr(it.SourceItemID)
		writeStr(it.Title)
		writeStr(string(it.Harness))
		writeStr(it.Model)
		writeStr(it.ReasoningEffort)
		writeStr(it.Role)
		writeStr(it.ActivityDetail)
		inspectable := it.ChildSessionID != "" && app.canInspectChildSubagent(it.ChildSessionID)
		writeStr(fmt.Sprintf("%t|%d|%t|%t", it.WaitingApproval, it.PendingApprovalCount, it.BackgroundWaiting, inspectable))
	}
	return h.Sum64()
}

func (app *App) renderActiveSubagentsTray(_ ThemeSpec, _ *threadItem, maxW float32) {
	c := ui.Current()

	readItems := func() (*threadItem, []client.ActiveSubagentItem) {
		app.timelineRev.Get()
		app.sidebarRev.Get()
		app.shellRev.Get()
		ensureString(&app.activeThreadIDSig).Get()
		cur := app.activeThread()
		return cur, app.activeSubagentsForThread(cur)
	}

	summaryFn := func() string {
		app.themeRev.Get()
		cur, items := readItems()
		summary, _, _ := formatBackgroundTraySummary(app, cur, items)
		return summary
	}

	ui.Column().Key("composer-subagent-tray").
		Style(
			style.Width(style.Fill),
			style.MaxWidth(maxW),
			style.Padding(SpaceTight, Space3),
			style.Gap(SpaceTight),
			style.Radius(RadiusXL),
			transitionInlineTray().attr(),
			style.Dynamic(func() style.Attr {
				app.themeRev.Get()
				_, items := readItems()
				spec := app.currentTheme()
				borderCol := spec.Tokens.HairlineBorder
				for _, it := range items {
					if it.WaitingApproval {
						borderCol = spec.Tokens.StatusApproval.Alpha(0.45)
						break
					}
				}
				return style.Of(
					style.Background(spec.Tokens.TrayBg),
					style.BorderWidth(1),
					style.BorderColor(borderCol),
				)
			}),
		).
		Children(func() {
			// Collapsed / toggleable header row
			ui.Row().Key("subagent-tray-header").
				Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(Space2)).
				Children(func() {
					toggle := ui.Row().Key("subagent-tray-toggle").
						Role(ui.RoleButton).
						Expanded(func() bool {
							app.timelineRev.Get()
							return app.subagentTrayExpanded
						}).
						Label(summaryFn).
						Focusable().
						KeepFocus().
						TabStop(false).
						Style(
							style.Grow(1),
							style.MinWidth(0),
							style.Align(style.Center),
							style.Gap(Space2),
							style.Cursor(style.CursorPointer),
						)
					toggle.OnClick(func() {
						cur := app.activeThread()
						if len(app.activeSubagentsForThread(cur)) == 0 && (cur == nil || len(cur.BackgroundActivities) == 0) {
							return
						}
						app.subagentTrayExpanded = !app.subagentTrayExpanded
						app.notifyTimeline()
					})
					toggle.Children(func() {
						type subagentHeaderKey struct {
							count        int
							bgSubagents  int
							bgTools      int
							sig          uint64
							expanded     bool
							animate      bool
							reduceMotion bool
							locale       string
							themeRev     uint64
						}
						ui.DynamicOn(func() subagentHeaderKey {
							tRev := app.themeRev.Get()
							cur, items := readItems()
							bgSub, bgTools := 0, 0
							if threadHasBackgroundActivity(cur) {
								bgSub = cur.BackgroundSubagents
								bgTools = cur.BackgroundTools
							}
							return subagentHeaderKey{
								count:        len(items),
								bgSubagents:  bgSub,
								bgTools:      bgTools,
								sig:          app.activeSubagentsTraySignature(cur, items),
								expanded:     app.subagentTrayExpanded,
								animate:      app.shouldAnimateThinkingIn(c),
								reduceMotion: c != nil && c.Preferences().ReduceMotion,
								locale:       app.effectiveLocale(),
								themeRev:     tRev,
							}
						}, func(hk subagentHeaderKey) {
							if hk.count == 0 && hk.bgSubagents == 0 && hk.bgTools == 0 {
								return
							}
							cur := app.activeThread()
							items := app.activeSubagentsForThread(cur)
							if len(items) == 0 && !threadHasBackgroundActivity(cur) {
								return
							}
							spec := app.currentTheme()
							animate := hk.animate
							reduceMotion := hk.reduceMotion
							summary, waitingCount, bgOnly := formatBackgroundTraySummary(app, cur, items)
							anyWaiting := waitingCount > 0

							// 1. Leading semantic animated indicator
							if anyWaiting {
								apprCol := spec.Tokens.StatusApproval
								ui.Box().Key("subagent-tray-approval-indicator").
									AccessHidden(true).
									Style(style.Width(14), style.Height(14), style.NoShrink(true)).
									Draw(func(p *ui.Painter, r ui.Rect) {
										drawSubagentApprovalPulseDot(p, r, apprCol, animate, reduceMotion)
									})
							} else {
								workCol := spec.Tokens.StatusWorking
								if workCol.A == 0 && spec.UI != nil {
									workCol = spec.UI.Accent
								}
								slowLoader := false
								if bgOnly {
									if spec.Tokens.StatusBackground.IsSet() {
										workCol = spec.Tokens.StatusBackground
									} else {
										workCol = workCol.Alpha(0.62)
									}
									slowLoader = true
								}
								mutedCol := style.Palette.TextMuted
								if spec.UI != nil && spec.UI.TextMuted.IsSet() {
									mutedCol = spec.UI.TextMuted
								}
								strokeW := spec.Tokens.GlyphStroke
								if strokeW <= 0 {
									strokeW = GlyphStrokeWeight(spec.Dark)
								}
								ui.Box().Key("subagent-tray-running-indicator").
									AccessHidden(true).
									Style(style.Width(16), style.Height(14), style.NoShrink(true)).
									Draw(func(p *ui.Painter, r ui.Rect) {
										drawSubagentRelayLoader(p, r, workCol, mutedCol, strokeW, animate, reduceMotion, slowLoader)
									})
							}

							// 2. Distinct harness brand logos (up to 3, 14px)
							harnesses := distinctActiveSubagentHarnesses(items, 3)
							if len(harnesses) > 0 {
								ui.Row().Key("subagent-tray-harnesses").
									Style(style.Align(style.Center), style.Gap(Space1), style.NoShrink(true)).
									Children(func() {
										for _, hkKind := range harnesses {
											renderBrandLogo(protocol.ResolveHarnessBrand(hkKind), 14).AccessHidden(true)
										}
									})
							}

							// 3. Summary label
							labelCol := style.Palette.Text
							if anyWaiting {
								labelCol = spec.Tokens.StatusApproval
							} else if bgOnly {
								if spec.Tokens.StatusBackground.IsSet() {
									labelCol = spec.Tokens.StatusBackground
								} else {
									labelCol = style.Palette.TextMuted
								}
							}
							ui.Text(summary).
								Style(
									style.Font(platformChatFont()),
									style.FontSize(12),
									style.FontWeight(style.Medium),
									style.FontFeatures("tnum"),
									style.SingleLine(true),
									style.Ellipsis("…"),
									style.MinWidth(0),
									style.Grow(1),
									style.TextColor(labelCol),
								)

							// 4. Optional concise right meta when 1 item & collapsed (no waiting approval)
							if len(items) == 1 && !hk.expanded && !anyWaiting {
								if model := strings.TrimSpace(items[0].Model); model != "" {
									ui.Text(model).
										Style(
											style.FontSize(11),
											style.SingleLine(true),
											style.Ellipsis("…"),
											style.MaxWidth(150),
											style.NoShrink(true),
											style.TextColor(style.Palette.TextMuted),
										)
								}
							} else if bgOnly && !hk.expanded && cur != nil {
								bgSum := threadBackgroundSummary(cur)
								app.renderLiveWaitElapsedText(c, bgSum.EarliestStartedAtMs, true, 11)
							}

							// 5. Chevron toggle (when expandable subagent or structured background rows exist)
							if len(items) > 0 || (cur != nil && len(cur.BackgroundActivities) > 0) {
								chevron := "▾"
								if hk.expanded {
									chevron = "▴"
								}
								ui.Text(chevron).Style(
									style.FontSize(11),
									style.NoShrink(true),
									style.TextColor(style.Palette.TextMuted),
								)
							}
						})
					})

					// Quick Review pill on collapsed header when any subagent needs approval
					type subagentQuickReviewKey struct {
						show           bool
						childSessionID string
						sourceItemID   string
						locale         string
						themeRev       uint64
					}
					ui.DynamicOn(func() subagentQuickReviewKey {
						tRev := app.themeRev.Get()
						_, items := readItems()
						if len(items) == 0 || app.subagentTrayExpanded {
							return subagentQuickReviewKey{themeRev: tRev}
						}
						for i := range items {
							if items[i].WaitingApproval {
								return subagentQuickReviewKey{
									show:           true,
									childSessionID: items[i].ChildSessionID,
									sourceItemID:   items[i].SourceItemID,
									locale:         app.effectiveLocale(),
									themeRev:       tRev,
								}
							}
						}
						return subagentQuickReviewKey{themeRev: tRev}
					}, func(rk subagentQuickReviewKey) {
						if !rk.show {
							return
						}
						spec := app.currentTheme()
						m := app.msgs()
						targetChildID := rk.childSessionID
						targetSourceID := rk.sourceItemID
						reviewBtn := ui.ButtonBase().Key("btn-subagent-tray-quick-review").
							Role(ui.RoleButton).
							Label(m.SubagentTrayActionReview()).
							KeepFocus().
							TabStop(false).
							Style(
								style.NoShrink(true),
								style.Padding(SpaceHair, Space2),
								style.Radius(RadiusMD),
								style.Cursor(style.CursorPointer),
								style.BorderWidth(0),
								style.Background(spec.Tokens.StatusApproval.Alpha(0.16)),
								style.Hover(style.Background(spec.Tokens.StatusApproval.Alpha(0.24))),
								style.Pressed(style.Background(spec.Tokens.StatusApproval.Alpha(0.30))),
								transitionInteractiveColors().attr(),
							)
						reviewBtn.Children(func() {
							ui.Text(m.SubagentTrayActionReview()).Style(
								style.Font(platformChatFont()),
								style.FontSize(11),
								style.FontWeight(style.Semibold),
								style.SingleLine(true),
								style.TextColor(spec.Tokens.StatusApproval),
							)
						})
						reviewBtn.OnClick(func() {
							if targetChildID != "" && app.openChildSubagentThread(targetChildID) {
								return
							}
							app.locateSubagentInTimeline(app.activeThread(), targetSourceID, targetChildID)
						})
					})

					// Quiet secondary action to stop watching background subagents/tools when idle.
					type bgStopWaitingKey struct {
						show     bool
						threadID string
						locale   string
						themeRev uint64
					}
					ui.DynamicOn(func() bgStopWaitingKey {
						tRev := app.themeRev.Get()
						cur, _ := readItems()
						if cur == nil || isThreadRunningItem(cur) || !threadHasBackgroundActivity(cur) || !cur.Capabilities.SupportsCancel {
							return bgStopWaitingKey{themeRev: tRev}
						}
						return bgStopWaitingKey{
							show:     true,
							threadID: cur.ID,
							locale:   app.effectiveLocale(),
							themeRev: tRev,
						}
					}, func(sk bgStopWaitingKey) {
						if !sk.show {
							return
						}
						spec := app.currentTheme()
						m := app.msgs()
						stopBtn := ui.ButtonBase().Key("btn-bg-tray-stop-waiting").
							Role(ui.RoleButton).
							Label(m.BgTrayStopWaiting()).
							KeepFocus().
							TabStop(false).
							Style(
								style.NoShrink(true),
								style.Padding(SpaceHair, Space2),
								style.Radius(RadiusMD),
								style.Cursor(style.CursorPointer),
								style.BorderWidth(0),
								style.Background(spec.Tokens.SecondaryBtnBg),
								style.Hover(style.Background(spec.Tokens.SecondaryBtnHover)),
								style.Pressed(style.Background(spec.Tokens.SecondaryBtnActive)),
								transitionInteractiveColors().attr(),
							)
						stopBtn.Children(func() {
							ui.Text(m.BgTrayStopWaiting()).Style(
								style.Font(platformChatFont()),
								style.FontSize(11),
								style.FontWeight(style.Medium),
								style.SingleLine(true),
								style.TextColor(style.Palette.TextMuted),
							)
						})
						stopBtn.OnClick(func() {
							app.cancelActiveTurn(app.threadByID(sk.threadID))
						})
					})
				})

			// Expanded scrollable list of active subagents and background activities
			ui.Show(func() bool {
				app.timelineRev.Get()
				app.sidebarRev.Get()
				cur := app.activeThread()
				return app.subagentTrayExpanded && (len(app.activeSubagentsForThread(cur)) > 0 || (cur != nil && len(cur.BackgroundActivities) > 0))
			}, func() {
				ui.ScrollView().Key("subagent-tray-scroll").
					Style(style.Width(style.Fill), style.MaxHeight(180), transitionDisclosureBody().attr()).
					Children(func() {
						ui.Column().Key("subagent-tray-list").
							Style(style.Width(style.Fill), style.Gap(0)).
							Children(func() {
								type subagentListKey struct {
									count    int
									bgCount  int
									sig      uint64
									threadID string
									locale   string
									themeRev uint64
								}
								ui.DynamicOn(func() subagentListKey {
									tRev := app.themeRev.Get()
									cur, items := readItems()
									tid := ""
									bgCount := 0
									if cur != nil {
										tid = cur.ID
										if threadHasBackgroundActivity(cur) {
											bgCount = len(cur.BackgroundActivities)
										}
									}
									return subagentListKey{
										count:    len(items),
										bgCount:  bgCount,
										sig:      app.activeSubagentsTraySignature(cur, items),
										threadID: tid,
										locale:   app.effectiveLocale(),
										themeRev: tRev,
									}
								}, func(lk subagentListKey) {
									if lk.count == 0 && lk.bgCount == 0 {
										return
									}
									cur := app.activeThread()
									items := app.activeSubagentsForThread(cur)
									spec := app.currentTheme()
									m := app.msgs()
									if len(items) == 0 && cur != nil && len(cur.BackgroundActivities) > 0 {
										bgCol := spec.Tokens.StatusBackground
										if bgCol.A == 0 {
											bgCol = spec.Tokens.StatusWorking
										}
										for _, bg := range cur.BackgroundActivities {
											item := bg
											kindLabel := m.BgActivityKindCommand()
											switch item.Kind {
											case protocol.BackgroundActivitySubagent:
												kindLabel = m.BgActivityKindSubagent()
											case protocol.BackgroundActivityTimer:
												kindLabel = m.BgActivityKindTimer()
											case protocol.BackgroundActivityPeerWatch:
												kindLabel = m.BgActivityKindPeerWatch()
											case protocol.BackgroundActivitySwarm:
												kindLabel = m.BgActivityKindSwarm()
											}
											titleText := strings.TrimSpace(item.Title)
											if titleText == "" {
												titleText = item.ID
											}
											ui.Row().Key("bg-tray-item-"+item.ID).
												Style(
													style.Width(style.Fill),
													style.Padding(SpaceTight, Space1),
													style.Gap(Space2),
													style.Align(style.Center),
													style.BorderWidth(1, 0, 0, 0),
													style.BorderColor(spec.Tokens.HairlineBorder),
													style.Hover(style.Background(style.Palette.SurfaceHover)),
												).
												Children(func() {
													ui.Box().AccessHidden(true).Style(
														style.Width(7),
														style.Height(7),
														style.Radius(RadiusPill),
														style.NoShrink(true),
														style.Background(bgCol),
													)
													ui.Text(kindLabel).Style(
														style.FontSize(10.5),
														style.FontWeight(style.Medium),
														style.SingleLine(true),
														style.NoShrink(true),
														style.Padding(1, SpaceTight),
														style.Radius(RadiusSM),
														style.TextColor(bgCol),
														style.Background(bgCol.Alpha(0.14)),
													)
													ui.Text(titleText).
														Tooltip(titleText).
														Style(
															style.Font(platformChatFont()),
															style.FontSize(12),
															style.SingleLine(true),
															style.Ellipsis("…"),
															style.MinWidth(0),
															style.Grow(1),
															style.TextColor(style.Palette.Text),
														)
													app.renderLiveWaitElapsedText(c, item.StartedAtMs, false, 11)
												})
										}
										return
									}
									if len(items) == 0 {
										return
									}
									for _, it := range items {
										item := it
										dotCol := spec.Tokens.StatusWorking
										if dotCol.A == 0 && spec.UI != nil {
											dotCol = spec.UI.Accent
										}
										if item.WaitingApproval {
											dotCol = spec.Tokens.StatusApproval
										} else if item.BackgroundWaiting {
											dotCol = dotCol.Alpha(0.62)
										}
										inspectable := item.ChildSessionID != "" && app.canInspectChildSubagent(item.ChildSessionID)
										titleText := strings.TrimSpace(item.Title)
										if titleText == "" {
											titleText = item.ChildSessionID
										}
										detailLine := formatSubagentTrayDetailLine(item)

										ui.Row().Key("subagent-tray-item-"+item.ID).
											Style(
												style.Width(style.Fill),
												style.Padding(SpaceTight, Space1),
												style.Gap(Space2),
												style.Align(style.Center),
												style.Radius(0),
												transitionInteractiveColors().attr(),
												style.Background(spec.Transparent),
												style.BorderWidth(1, 0, 0, 0),
												style.BorderColor(spec.Tokens.HairlineBorder),
												style.Hover(style.Background(style.Palette.SurfaceHover)),
											).
											Children(func() {
												// Left: semantic dot + harness logo
												ui.Row().Style(style.Align(style.Center), style.Gap(SpaceTight), style.NoShrink(true)).Children(func() {
													ui.Box().AccessHidden(true).Style(
														style.Width(7),
														style.Height(7),
														style.Radius(RadiusPill),
														style.NoShrink(true),
														style.Background(dotCol),
													)
													if hk := client.CanonicalHarnessKind(item.Harness); hk != "" {
														renderBrandLogo(protocol.ResolveHarnessBrand(hk), 14).AccessHidden(true)
													}
												})

												// Middle: title + role chip, and muted model·effort·detail line
												ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(SpaceHair)).Children(func() {
													ui.Row().Style(style.Width(style.Fill), style.MinWidth(0), style.Align(style.Center), style.Gap(SpaceTight)).Children(func() {
														ui.Text(titleText).
															Tooltip(titleText).
															Style(
																style.Font(platformChatFont()),
																style.FontSize(12),
																style.FontWeight(style.Semibold),
																style.SingleLine(true),
																style.Ellipsis("…"),
																style.MinWidth(0),
																style.TextColor(style.Palette.Text),
															)
														if role := strings.TrimSpace(item.Role); role != "" {
															ui.Text(role).Style(
																style.Font(platformChatFont()),
																style.FontSize(10.5),
																style.SingleLine(true),
																style.NoShrink(true),
																style.Padding(1, SpaceTight),
																style.Radius(RadiusSM),
																style.TextColor(style.Palette.TextMuted),
																style.Background(spec.Tokens.CardBg),
																style.BorderWidth(0),
															)
														}
													})
													if detailLine != "" {
														ui.Text(detailLine).
															Tooltip(detailLine).
															Style(
																style.Font(platformChatFont()),
																style.FontSize(11),
																style.FontFeatures("tnum"),
																style.SingleLine(true),
																style.Ellipsis("…"),
																style.MinWidth(0),
																style.TextColor(style.Palette.TextMuted),
															)
													}
												})

												// Right: compact Review / Inspect / Locate action button
												actionLabel := m.SubagentTrayActionLocate()
												isReview := false
												isInspect := false
												if item.WaitingApproval && inspectable {
													actionLabel = m.SubagentTrayActionReview()
													isReview = true
												} else if inspectable {
													actionLabel = m.SubagentTrayActionInspect()
													isInspect = true
												}

												var btnBg, btnHover, btnPress, btnText style.Color
												switch {
												case isReview:
													btnBg = spec.Tokens.StatusApproval.Alpha(0.16)
													btnHover = spec.Tokens.StatusApproval.Alpha(0.24)
													btnPress = spec.Tokens.StatusApproval.Alpha(0.30)
													btnText = spec.Tokens.StatusApproval
												default:
													// Neutral secondary button plate for Inspect and Locate.
													btnBg = spec.Tokens.SecondaryBtnBg
													btnHover = spec.Tokens.SecondaryBtnHover
													btnPress = spec.Tokens.SecondaryBtnActive
													btnText = style.Palette.Text
												}

												actBtn := ui.ButtonBase().Key(fmt.Sprintf("btn-subagent-tray-act-%s", item.ID)).
													Role(ui.RoleButton).
													Label(actionLabel).
													KeepFocus().
													TabStop(false).
													Style(
														style.NoShrink(true),
														style.Height(24),
														style.Padding(0, Space2),
														style.Radius(RadiusMD),
														style.Align(style.Center),
														style.Justify(style.Center),
														style.Cursor(style.CursorPointer),
														style.BorderWidth(0),
														style.Background(btnBg),
														style.Hover(style.Background(btnHover)),
														style.Pressed(style.Background(btnPress)),
														transitionInteractiveColors().attr(),
													)
												actBtn.Children(func() {
													ui.Text(actionLabel).Style(
														style.Font(platformChatFont()),
														style.FontSize(11),
														style.FontWeight(style.Medium),
														style.SingleLine(true),
														style.TextColor(btnText),
													)
												})
												actBtn.OnClick(func() {
													if isReview || isInspect {
														if app.openChildSubagentThread(item.ChildSessionID) {
															return
														}
													}
													app.locateSubagentInTimeline(cur, item.SourceItemID, item.ChildSessionID)
												})
											})
									}
								})
							})
					})
			})
		})
}

func (app *App) renderEphemeralChildBanner(_ ThemeSpec) {
	ui.Show(func() bool {
		ensureString(&app.activeThreadIDSig).Get()
		app.shellRev.Get()
		app.sidebarRev.Get()
		app.timelineRev.Get()
		return !app.draftProjectMode && app.viewingArchivedThread == nil && app.viewingEphemeralThread != nil
	}, func() {
		ui.Row().Key("ephemeral-child-banner").
			Role(ui.RoleStatus).
			Style(
				style.Width(style.Fill),
				style.Padding(SpaceTight, 14),
				style.Gap(Space2),
				style.Align(style.Center),
				style.BorderWidth(0, 0, 1, 0),
				transitionInlineBanner().attr(),
				style.Dynamic(func() style.Attr {
					app.themeRev.Get()
					app.timelineRev.Get()
					spec := app.currentTheme()
					bgCol := spec.Tokens.StatusWorking.Alpha(0.10)
					if cur := app.viewingEphemeralThread; cur != nil && (cur.PendingApproval != nil || cur.Status == protocol.SessionWaitingApproval) {
						bgCol = spec.Tokens.StatusApproval.Alpha(0.12)
					}
					return style.Of(
						style.Background(bgCol),
						style.BorderColor(spec.Tokens.HairlineBorder),
					)
				}),
			).
			Children(func() {
				ui.Dynamic(func() {
					app.shellRev.Get()
					app.timelineRev.Get()
					app.themeRev.Get()
					cur := app.viewingEphemeralThread
					if cur == nil {
						return
					}
					spec := app.currentTheme()
					dotCol := spec.Tokens.StatusDone
					switch {
					case cur.PendingApproval != nil || cur.Status == protocol.SessionWaitingApproval:
						dotCol = spec.Tokens.StatusApproval
					case isThreadRunningItem(cur):
						dotCol = spec.Tokens.StatusWorking
					case cur.Status == protocol.SessionError:
						dotCol = spec.Tokens.StatusFailed
					}
					ui.Box().AccessHidden(true).Style(
						style.Width(7),
						style.Height(7),
						style.Radius(RadiusPill),
						style.NoShrink(true),
						style.Background(dotCol),
					)
					if hk := client.CanonicalHarnessKind(cur.effectiveLastTurnHarness()); hk != "" {
						renderBrandLogo(protocol.ResolveHarnessBrand(hk), 14).AccessHidden(true)
					}
				})

				ui.Text(func() string {
					app.shellRev.Get()
					app.timelineRev.Get()
					app.themeRev.Get()
					title := ""
					if cur := app.viewingEphemeralThread; cur != nil {
						title = strings.TrimSpace(cur.Title)
						if title == "" {
							title = cur.ID
						}
					}
					return app.msgs().SubagentTrayViewingChildBanner(title)
				}).Style(
					style.Font(platformChatFont()),
					style.FontSize(12),
					style.FontWeight(style.Medium),
					style.SingleLine(true),
					style.Ellipsis("…"),
					style.MinWidth(0),
					style.Grow(1),
					style.TextColor(style.Palette.Text),
				)

				backBtn := ui.ButtonBase().Key("btn-ephemeral-banner-back").
					Role(ui.RoleButton).
					Group().
					Label(func() string {
						app.shellRev.Get()
						app.themeRev.Get()
						return app.msgs().SubagentTrayBackToParent()
					}).
					KeepFocus().
					Style(
						style.Height(26),
						style.Padding(0, Space2),
						style.Gap(Space1),
						style.Radius(RadiusMD),
						style.Align(style.Center),
						style.Justify(style.Center),
						style.Cursor(style.CursorPointer),
						style.NoShrink(true),
						transitionInteractiveColors().attr(),
						style.Dynamic(func() style.Attr {
							app.themeRev.Get()
							spec := app.currentTheme()
							return style.Of(
								style.BorderWidth(1),
								style.BorderColor(spec.Tokens.HairlineBorder),
								style.Background(spec.Tokens.SecondaryBtnBg),
								style.Hover(style.Background(spec.Tokens.SecondaryBtnHover)),
								style.Pressed(style.Background(spec.Tokens.SecondaryBtnActive)),
							)
						}),
					)
				backBtn.Children(func() {
					ui.Text("←").Style(
						style.FontSize(11.5),
						style.FontWeight(style.Medium),
						style.SingleLine(true),
						style.NoShrink(true),
						style.TextColor(style.Palette.Text),
					)
					ui.Text(func() string {
						app.shellRev.Get()
						app.themeRev.Get()
						return app.msgs().SubagentTrayBackToParent()
					}).Style(
						style.Font(platformChatFont()),
						style.FontSize(11.5),
						style.FontWeight(style.Medium),
						style.SingleLine(true),
						style.NoShrink(true),
						style.TextColor(style.Palette.Text),
					)
				})
				backBtn.OnClick(func() {
					app.returnFromEphemeralThread()
				})
			})
	})
}
