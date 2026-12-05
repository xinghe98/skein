package gui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
)

var structuredHarnesses = []protocol.HarnessKind{
	protocol.HarnessCodex,
	protocol.HarnessOMP,
	protocol.HarnessOpenCode,
	protocol.HarnessAntigravity,
}

type pendingToastItem struct {
	Text    string
	IsError bool
}

func isStructuredHarness(k protocol.HarnessKind) bool {
	switch k {
	case protocol.HarnessCodex, protocol.HarnessOMP, protocol.HarnessOpenCode, protocol.HarnessAntigravity:
		return true
	default:
		return false
	}
}

func normalizeEnvMode(raw string) string {
	if strings.EqualFold(strings.TrimSpace(raw), "worktree") {
		return "worktree"
	}
	return "local"
}

func defaultModelLabelForHarness(k protocol.HarnessKind, hs client.HostState, hasHost bool) string {
	if hasHost {
		for _, hi := range hs.Harnesses {
			if hi.Kind == k && len(hi.Models) > 0 {
				for _, mod := range hi.Models {
					if mod.Default && mod.ID != "" {
						return mod.ID
					}
				}
				if hi.Models[0].ID != "" {
					return hi.Models[0].ID
				}
			}
		}
	}
	switch k {
	case protocol.HarnessCodex:
		return "codex app-server"
	case protocol.HarnessOMP:
		return "omp"
	case protocol.HarnessOpenCode:
		return "opencode"
	case protocol.HarnessAntigravity:
		return "agy acp"
	default:
		if k != "" {
			return string(k)
		}
		return "codex"
	}
}

func (app *App) hostStateForID(hostID string) (client.HostState, bool) {
	if hostID != "" {
		if hs, ok := app.hostMap[hostID]; ok {
			return hs, true
		}
		resolved := app.resolvePoolHostID(hostID)
		if hs, ok := app.hostMap[resolved]; ok {
			return hs, true
		}
		if hs, ok := lookupPoolHostState(hostID, app.hostMap, app.hosts); ok {
			return hs, true
		}
	}
	return app.activeHostState()
}

// resolveNewThreadHarness picks the harness for a new thread on hostID:
//  1. Explicit runtime preference (`preferredHarness`) or persisted `default_harness`
//  2. Active thread's structured harness
//  3. First available probed harness reported by the host
//  4. Fallback to `protocol.HarnessCodex`
func (app *App) resolveNewThreadHarness(hostID string) protocol.HarnessKind {
	if isStructuredHarness(app.preferredHarness) {
		return app.preferredHarness
	}
	if cfgDefault := protocol.HarnessKind(strings.TrimSpace(app.defaultHarness)); isStructuredHarness(cfgDefault) {
		return cfgDefault
	}
	if th := app.activeThread(); th != nil && isStructuredHarness(th.Harness) {
		return th.Harness
	}
	if hs, ok := app.hostStateForID(hostID); ok {
		for _, hi := range hs.Harnesses {
			if hi.Available && isStructuredHarness(hi.Kind) {
				return hi.Kind
			}
		}
	}
	return protocol.HarnessCodex
}

func (app *App) projectByID(projectID string) *projectGroup {
	for _, pg := range app.projects {
		if pg.ID == projectID {
			return pg
		}
	}
	return nil
}

func (app *App) findThreadByID(sessionID string) *threadItem {
	if sessionID == "" {
		return nil
	}
	for _, pg := range app.projects {
		for _, th := range pg.Threads {
			if th.ID == sessionID {
				return th
			}
		}
	}
	return nil
}

// resolveMergeTargetBranch returns th.BaseBranch -> owning project's DefaultBranch -> "main".
func (app *App) resolveMergeTargetBranch(th *threadItem) string {
	if th != nil {
		if b := strings.TrimSpace(th.BaseBranch); b != "" {
			return b
		}
		if pg := app.projectByID(th.ProjectID); pg != nil {
			if b := strings.TrimSpace(pg.DefaultBranch); b != "" {
				return b
			}
		}
	}
	return "main"
}

// hasAlternativeAvailableHarness reports whether another probed available structured
// harness exists on th's host (enabling cross-harness portable-handoff forking).
func (app *App) hasAlternativeAvailableHarness(th *threadItem) bool {
	if th == nil {
		return false
	}
	hs, ok := app.hostStateForID(th.HostID)
	if !ok || len(hs.Harnesses) == 0 {
		return false
	}
	for _, hi := range hs.Harnesses {
		if hi.Available && isStructuredHarness(hi.Kind) && hi.Kind != th.Harness {
			return true
		}
	}
	return false
}

// harnessOptionStatus inspects host probe metadata for kind.
func (app *App) harnessOptionStatus(hostID string, kind protocol.HarnessKind) (selectable bool, available bool, displayName string) {
	displayName = string(kind)
	hs, ok := app.hostStateForID(hostID)
	if ok && len(hs.Harnesses) > 0 {
		for _, hi := range hs.Harnesses {
			if hi.Kind == kind {
				if strings.TrimSpace(hi.DisplayName) != "" {
					displayName = hi.DisplayName
				}
				return hi.Available, hi.Available, displayName
			}
		}
		return false, false, displayName
	}
	return true, true, displayName
}

func (app *App) projectWorktreesForThread(th *threadItem) []protocol.WorktreeInfo {
	if th == nil {
		return nil
	}
	var wts []protocol.WorktreeInfo
	if pg := app.projectByID(th.ProjectID); pg != nil && len(pg.Worktrees) > 0 {
		wts = append(wts, pg.Worktrees...)
	}
	if len(wts) == 0 && (th.WorktreeID != "" || th.WorktreeName != "") {
		wtID := th.WorktreeID
		if wtID == "" {
			wtID = th.ProjectID + "-" + th.WorktreeName
		}
		wts = append(wts, protocol.WorktreeInfo{
			ID:         wtID,
			ProjectID:  th.ProjectID,
			Name:       th.WorktreeName,
			Path:       th.WorktreePath,
			Branch:     th.BranchName,
			BaseBranch: th.BaseBranch,
			IsMain:     th.IsMainWorktree,
		})
	}
	return wts
}

func isThreadRunning(th *threadItem) bool {
	return th != nil && (th.Status == protocol.SessionRunning || (len(th.Messages) > 0 && !th.Messages[len(th.Messages)-1].Done))
}

func (app *App) threadControlBlockedReason(th *threadItem) string {
	if app.isActiveHostSyncing() {
		return app.msgs().TooltipSyncingBlocked()
	}
	if isThreadRunning(th) {
		return app.msgs().ErrSessionBusy()
	}
	return ""
}

func (app *App) worktreeSessionCount(projectID, worktreeID string) int {
	trimmedWT := strings.TrimSpace(worktreeID)
	if projectID == "" && trimmedWT == "" {
		return 0
	}
	if app.pool != nil {
		snap := app.pool.Snapshot()
		if app.usingLivePool || len(snap.Sessions) > 0 {
			wts := snap.Worktrees[projectID]
			if len(wts) == 0 {
				if pg := app.projectByID(projectID); pg != nil {
					wts = pg.Worktrees
				}
			}
			targetKey := canonicalWorktreeKey(projectID, trimmedWT, wts)
			count := 0
			for _, sess := range snap.Sessions {
				sessProjID := sess.ProjectID
				if sessProjID == "" {
					sessProjID = "proj-" + sess.HostID
				}
				if projectID != "" && sessProjID != projectID {
					continue
				}
				if canonicalWorktreeKey(sessProjID, sess.WorktreeID, wts) == targetKey {
					count++
				}
			}
			return count
		}
	}
	pg := app.projectByID(projectID)
	if pg == nil {
		return 0
	}
	targetKey := canonicalWorktreeKey(projectID, trimmedWT, pg.Worktrees)
	count := 0
	for _, th := range pg.Threads {
		if canonicalWorktreeKey(projectID, th.WorktreeID, pg.Worktrees) == targetKey {
			count++
		}
	}
	return count
}

func recomputeProjectWorktreeCounts(pg *projectGroup) {
	if pg == nil {
		return
	}
	counts := make(map[string]int, len(pg.Threads))
	for _, th := range pg.Threads {
		key := canonicalWorktreeKey(pg.ID, th.WorktreeID, pg.Worktrees)
		counts[key]++
	}
	for _, th := range pg.Threads {
		key := canonicalWorktreeKey(pg.ID, th.WorktreeID, pg.Worktrees)
		th.SharedWorktreeCount = max(1, counts[key])
	}
}

func (app *App) sharedWorktreeThreadTitles(th *threadItem) string {
	if th == nil {
		return ""
	}
	pg := app.projectByID(th.ProjectID)
	var wts []protocol.WorktreeInfo
	if pg != nil {
		wts = pg.Worktrees
	}
	targetKey := canonicalWorktreeKey(th.ProjectID, th.WorktreeID, wts)
	var others []string
	var all []string
	if pg != nil {
		for _, item := range pg.Threads {
			if canonicalWorktreeKey(th.ProjectID, item.WorktreeID, wts) != targetKey {
				continue
			}
			title := strings.TrimSpace(item.Title)
			if title == "" {
				title = item.ID
			}
			all = append(all, title)
			if item.ID != th.ID {
				others = append(others, title)
			}
		}
	}
	if len(others) > 0 {
		return strings.Join(others, ", ")
	}
	if len(all) > 0 {
		return strings.Join(all, ", ")
	}
	if strings.TrimSpace(th.WorktreeName) != "" {
		return th.WorktreeName
	}
	return th.BranchName
}

// orderThreadsByLineage groups forked child sessions immediately beneath their parent
// while preserving relative ordering of sibling roots and sibling children.
func orderThreadsByLineage(threads []*threadItem) []*threadItem {
	if len(threads) <= 1 {
		return threads
	}
	byID := make(map[string]*threadItem, len(threads))
	for _, th := range threads {
		byID[th.ID] = th
	}
	childrenByParent := make(map[string][]*threadItem)
	var roots []*threadItem
	for _, th := range threads {
		if th.ParentSessionID != "" && th.ParentSessionID != th.ID && byID[th.ParentSessionID] != nil {
			childrenByParent[th.ParentSessionID] = append(childrenByParent[th.ParentSessionID], th)
		} else {
			roots = append(roots, th)
		}
	}

	out := make([]*threadItem, 0, len(threads))
	visited := make(map[string]bool, len(threads))
	var visit func(th *threadItem)
	visit = func(th *threadItem) {
		if visited[th.ID] {
			return
		}
		visited[th.ID] = true
		out = append(out, th)
		for _, ch := range childrenByParent[th.ID] {
			visit(ch)
		}
	}
	for _, r := range roots {
		visit(r)
	}
	// Safety guard for any cyclic parent references: never drop threads.
	for _, th := range threads {
		if !visited[th.ID] {
			visit(th)
		}
	}
	return out
}

func threadLineageDepth(pg *projectGroup, th *threadItem) int {
	if pg == nil || th == nil || th.ParentSessionID == "" {
		return 0
	}
	byID := make(map[string]*threadItem, len(pg.Threads))
	for _, item := range pg.Threads {
		byID[item.ID] = item
	}
	depth := 0
	seen := map[string]bool{th.ID: true}
	cur := th.ParentSessionID
	for cur != "" && depth < 4 {
		depth++
		parent, ok := byID[cur]
		if !ok || seen[parent.ID] {
			break
		}
		seen[parent.ID] = true
		cur = parent.ParentSessionID
	}
	return depth
}

func (app *App) enqueueToast(text string, isError bool) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return
	}
	app.poolMu.Lock()
	app.pendingToasts = append(app.pendingToasts, pendingToastItem{Text: trimmed, IsError: isError})
	app.poolMu.Unlock()
}

// -----------------------------------------------------------------------------
// In-Place Harness Switch, Worktree Selection, Env Mode & Child Merge-Back
// -----------------------------------------------------------------------------

func (app *App) openHarnessSwitcher() {
	if app.securityAlert != nil {
		return
	}
	th := app.activeThread()
	if th == nil {
		return
	}
	if reason := app.threadControlBlockedReason(th); reason != "" {
		app.showToastError(reason)
		return
	}
	app.dismissAllTransientOverlays(true)
	app.harnessSwitcherErr = ""
	app.harnessSwitcherOpen = true
	app.vim.SetMode(vim.ModeOverlay)
	app.vim.SetContext(vim.CtxOverlay)
}

func (app *App) closeHarnessSwitcher() {
	if !app.harnessSwitcherOpen || app.harnessSwitchInFlight {
		return
	}
	app.harnessSwitcherOpen = false
	app.harnessSwitcherErr = ""
	app.returnToNormalFocus(vim.CtxChat)
}

func (app *App) switchActiveThreadHarness(target protocol.HarnessKind) {
	if app.harnessSwitchInFlight || !isStructuredHarness(target) {
		return
	}
	th := app.activeThread()
	if th == nil {
		return
	}

	if th.Harness == target {
		if app.harnessSwitcherOpen {
			app.closeHarnessSwitcher()
		} else if app.vim.Mode() == vim.ModeOverlay {
			app.returnToNormalFocus(vim.CtxChat)
		}
		return
	}

	if reason := app.threadControlBlockedReason(th); reason != "" {
		if app.harnessSwitcherOpen {
			app.harnessSwitcherErr = reason
		} else {
			app.showToastError(reason)
		}
		return
	}

	m := app.msgs()
	successMsg := m.ToastHarnessSwitched(string(target))

	if app.pool != nil {
		if !app.hasLivePoolHost(th.HostID) {
			errMsg := m.RemoteHostDisconnectedErr()
			if app.harnessSwitcherOpen {
				app.harnessSwitcherErr = errMsg
			} else {
				app.showToastError(errMsg)
			}
			return
		}
		hostID := app.resolvePoolHostID(th.HostID)
		sessID := th.ID
		app.preferredHarness = target
		app.harnessSwitcherErr = ""
		app.harnessSwitchInFlight = true
		app.bgWG.Add(1)
		go func() {
			defer app.bgWG.Done()
			ctx, cancel := context.WithTimeout(app.bgCtx, 8*time.Second)
			defer cancel()
			_, err := app.pool.SetSessionHarness(ctx, hostID, sessID, target, "")
			app.poolMu.Lock()
			app.pendingHarnessDone = true
			if err != nil {
				app.pendingHarnessErr = localizeRPCErrorWith(m, err)
			} else {
				app.pendingHarnessSucceeded = true
				app.pendingHarnessErr = ""
				app.pendingToasts = append(app.pendingToasts, pendingToastItem{
					Text:    successMsg,
					IsError: false,
				})
			}
			app.poolMu.Unlock()
			app.poolDirty.Store(true)
			app.invalidateUI()
		}()
		return
	}

	hs, ok := app.hostStateForID(th.HostID)
	th.Harness = target
	th.ModelLabel = defaultModelLabelForHarness(target, hs, ok)
	app.preferredHarness = target
	if app.harnessSwitcherOpen {
		app.harnessSwitcherOpen = false
		app.harnessSwitcherErr = ""
		app.returnToNormalFocus(vim.CtxChat)
	} else if app.vim.Mode() == vim.ModeOverlay {
		app.returnToNormalFocus(vim.CtxChat)
	}
	app.showToast(successMsg, false)
}

func (app *App) openWorktreeSwitcher() {
	if app.securityAlert != nil {
		return
	}
	th := app.activeThread()
	if th == nil {
		return
	}
	if reason := app.threadControlBlockedReason(th); reason != "" {
		app.showToastError(reason)
		return
	}
	app.dismissAllTransientOverlays(true)
	app.worktreeSwitcherOpen = true
	app.worktreeNewBranchDraft = ""
	app.worktreeSwitcherErr = ""
	app.vim.SetMode(vim.ModeOverlay)
	app.vim.SetContext(vim.CtxOverlay)
}

func (app *App) closeWorktreeSwitcher() {
	if !app.worktreeSwitcherOpen || app.worktreeMoveInFlight {
		return
	}
	app.worktreeSwitcherOpen = false
	app.worktreeNewBranchDraft = ""
	app.worktreeSwitcherErr = ""
	app.returnToNormalFocus(vim.CtxChat)
}

func (app *App) moveActiveThreadWorktree(worktreeID string, createNew bool, branch string) {
	if app.worktreeMoveInFlight {
		return
	}
	th := app.activeThread()
	if th == nil {
		return
	}
	trimmedID := strings.TrimSpace(worktreeID)
	trimmedBranch := strings.TrimSpace(branch)
	wts := app.projectWorktreesForThread(th)
	if !createNew && (trimmedID == "" || canonicalWorktreeKey(th.ProjectID, trimmedID, wts) == canonicalWorktreeKey(th.ProjectID, th.WorktreeID, wts)) {
		if app.worktreeSwitcherOpen {
			app.closeWorktreeSwitcher()
		} else if app.vim.Mode() == vim.ModeOverlay {
			app.returnToNormalFocus(vim.CtxChat)
		}
		return
	}

	if reason := app.threadControlBlockedReason(th); reason != "" {
		if app.worktreeSwitcherOpen {
			app.worktreeSwitcherErr = reason
		} else {
			app.showToastError(reason)
		}
		return
	}

	m := app.msgs()
	baseBranch := app.resolveMergeTargetBranch(th)

	if app.pool != nil {
		if !app.hasLivePoolHost(th.HostID) {
			errMsg := m.RemoteHostDisconnectedErr()
			if app.worktreeSwitcherOpen {
				app.worktreeSwitcherErr = errMsg
			} else {
				app.showToastError(errMsg)
			}
			return
		}
		hostID := app.resolvePoolHostID(th.HostID)
		sessID := th.ID
		projID := th.ProjectID
		targetBranchHint := trimmedBranch
		if !createNew {
			for _, wt := range wts {
				if wt.ID == trimmedID {
					targetBranchHint = wt.Branch
					break
				}
			}
		}
		params := protocol.MoveSessionWorktreeParams{
			SessionID:      sessID,
			WorktreeID:     trimmedID,
			CreateWorktree: createNew,
			Branch:         trimmedBranch,
			BaseBranch:     baseBranch,
		}
		if createNew {
			params.WorktreeID = ""
		}

		app.worktreeSwitcherErr = ""
		app.worktreeMoveInFlight = true
		app.bgWG.Add(1)
		go func() {
			defer app.bgWG.Done()
			ctx, cancel := context.WithTimeout(app.bgCtx, 10*time.Second)
			defer cancel()
			updated, err := app.pool.MoveSessionWorktree(ctx, hostID, params)
			movedBranch := targetBranchHint
			if err == nil {
				if refreshedWTs, wtErr := app.pool.ListWorktrees(ctx, hostID, projID); wtErr == nil {
					for _, wt := range refreshedWTs {
						if wt.ID == updated.WorktreeID && wt.Branch != "" {
							movedBranch = wt.Branch
							break
						}
					}
				}
				if updated.WorktreeID != "" {
					_, _ = app.pool.DiffWorktree(ctx, hostID, updated.WorktreeID)
				}
				if movedBranch == "" {
					movedBranch = updated.WorktreeID
				}
			}
			app.poolMu.Lock()
			app.pendingWorktreeDone = true
			if err != nil {
				app.pendingWorktreeErr = localizeRPCErrorWith(m, err)
			} else {
				app.pendingWorktreeSucceeded = true
				app.pendingWorktreeErr = ""
				app.pendingToasts = append(app.pendingToasts, pendingToastItem{
					Text:    m.ToastWorktreeMoved(movedBranch),
					IsError: false,
				})
			}
			app.poolMu.Unlock()
			app.poolDirty.Store(true)
			app.invalidateUI()
		}()
		return
	}

	pg := app.projectByID(th.ProjectID)
	if createNew {
		app.nextMsgID++
		branchName := trimmedBranch
		if branchName == "" {
			branchName = fmt.Sprintf("skein/%06x", app.nextMsgID)
		}
		wtID := fmt.Sprintf("wt-%d", app.nextMsgID)
		wtName := fmt.Sprintf("wt-%d", app.nextMsgID)
		newWT := protocol.WorktreeInfo{
			ID:         wtID,
			ProjectID:  th.ProjectID,
			Name:       wtName,
			Branch:     branchName,
			BaseBranch: baseBranch,
			IsMain:     false,
		}
		if pg != nil {
			pg.Worktrees = append(pg.Worktrees, newWT)
		}
		th.WorktreeID = wtID
		th.WorktreeName = wtName
		th.BranchName = branchName
		th.BaseBranch = baseBranch
		th.IsMainWorktree = false
	} else if pg != nil {
		for _, wt := range pg.Worktrees {
			if wt.ID == trimmedID {
				th.WorktreeID = wt.ID
				th.WorktreeName = wt.Name
				th.WorktreePath = wt.Path
				th.BranchName = wt.Branch
				th.BaseBranch = wt.BaseBranch
				th.IsMainWorktree = wt.IsMain
				break
			}
		}
	}
	if pg != nil {
		recomputeProjectWorktreeCounts(pg)
	}
	if app.worktreeSwitcherOpen {
		app.worktreeSwitcherOpen = false
		app.worktreeNewBranchDraft = ""
		app.worktreeSwitcherErr = ""
		app.returnToNormalFocus(vim.CtxChat)
	} else if app.vim.Mode() == vim.ModeOverlay {
		app.returnToNormalFocus(vim.CtxChat)
	}
	app.showToast(m.ToastWorktreeMoved(th.BranchName), false)
}

func (app *App) toggleEnvMode() {
	next := "worktree"
	if normalizeEnvMode(app.envMode) == "worktree" {
		next = "local"
	}
	app.setDefaultEnvModePreference(next)
	m := app.msgs()
	lbl := m.EnvModeLocal()
	if next == "worktree" {
		lbl = m.EnvModeWorktree()
	}
	app.showToast(m.ToastEnvModeChanged(lbl), false)
}

func (app *App) openMergeBackPopover() {
	if app.securityAlert != nil {
		return
	}
	th := app.activeThread()
	if th == nil || th.ParentSessionID == "" {
		return
	}
	if app.mergeBackInFlight {
		return
	}
	if reason := app.threadControlBlockedReason(th); reason != "" {
		app.showToastError(reason)
		return
	}
	if app.mergeBackPopoverOpen {
		app.closeMergeBackPopover()
		return
	}
	app.commitPopoverOpen = false
	app.mergeBackErr = ""
	app.mergeBackPopoverOpen = true
}

func (app *App) closeMergeBackPopover() {
	if !app.mergeBackPopoverOpen || app.mergeBackInFlight {
		return
	}
	app.mergeBackPopoverOpen = false
	app.mergeBackErr = ""
	app.mergeBackNoteWasFocused = false
	if app.vim.Mode() != vim.ModeNormal {
		app.returnToNormalFocus(vim.CtxChat)
	}
}

func (app *App) mergeBackActiveThread(note string, startTurn bool) {
	if app.mergeBackInFlight {
		return
	}
	th := app.activeThread()
	if th == nil || th.ParentSessionID == "" {
		return
	}
	if reason := app.threadControlBlockedReason(th); reason != "" {
		if app.mergeBackPopoverOpen {
			app.mergeBackErr = reason
		} else {
			app.showToastError(reason)
		}
		return
	}
	m := app.msgs()
	parentTitle := th.ParentSessionID
	if parent := app.findThreadByID(th.ParentSessionID); parent != nil && strings.TrimSpace(parent.Title) != "" {
		parentTitle = parent.Title
	}
	trimmedNote := strings.TrimSpace(note)

	if app.pool != nil {
		if !app.hasLivePoolHost(th.HostID) {
			errMsg := m.RemoteHostDisconnectedErr()
			if app.mergeBackPopoverOpen {
				app.mergeBackErr = errMsg
			} else {
				app.showToastError(errMsg)
			}
			return
		}
		hostID := app.resolvePoolHostID(th.HostID)
		childID := th.ID
		successMsg := m.ToastMergeBackSucceeded(parentTitle)
		app.mergeBackErr = ""
		app.mergeBackInFlight = true
		app.bgWG.Add(1)
		go func() {
			defer app.bgWG.Done()
			ctx, cancel := context.WithTimeout(app.bgCtx, 10*time.Second)
			defer cancel()
			_, err := app.pool.MergeBackSession(ctx, hostID, protocol.MergeBackSessionParams{
				ChildSessionID: childID,
				Note:           trimmedNote,
				StartTurn:      startTurn,
			})
			app.poolMu.Lock()
			app.pendingMergeBackDone = true
			if err != nil {
				app.pendingMergeBackErr = localizeRPCErrorWith(m, err)
			} else {
				app.pendingMergeBackSucceeded = true
				app.pendingMergeBackErr = ""
				app.pendingToasts = append(app.pendingToasts, pendingToastItem{
					Text:    successMsg,
					IsError: false,
				})
			}
			app.poolMu.Unlock()
			app.poolDirty.Store(true)
			app.invalidateUI()
		}()
		return
	}

	if parent := app.findThreadByID(th.ParentSessionID); parent != nil {
		app.nextMsgID++
		summary := m.MergeBackOfflineSummary(th.Title, th.BranchName)
		if trimmedNote != "" {
			summary += "\n\n" + trimmedNote
		}
		parent.Messages = append(parent.Messages, &timelineMessage{
			ID:      app.nextMsgID,
			Role:    protocol.RoleAssistant,
			Content: summary,
			Done:    true,
		})
	}
	app.mergeBackErr = ""
	app.mergeBackNoteDraft = ""
	app.mergeBackStartTurn = false
	app.mergeBackNoteWasFocused = false
	if app.mergeBackPopoverOpen {
		app.mergeBackPopoverOpen = false
		if app.vim.Mode() != vim.ModeNormal {
			app.returnToNormalFocus(vim.CtxChat)
		}
	}
	app.showToast(m.ToastMergeBackSucceeded(parentTitle), false)
}

func (app *App) renderMergeBackPopover(c *ui.Context, spec ThemeSpec, anchor ui.Element, th *threadItem) {
	if !app.mergeBackPopoverOpen || th == nil || th.ParentSessionID == "" {
		return
	}
	t := c.Theme()
	m := app.msgs()
	busy := app.mergeBackInFlight
	parentTitle := th.ParentSessionID
	if parent := app.findThreadByID(th.ParentSessionID); parent != nil && strings.TrimSpace(parent.Title) != "" {
		parentTitle = parent.Title
	}

	pop := ui.Popover(c, anchor, &app.mergeBackPopoverOpen, func() {
		ui.Column(c.Key("merge-back-popover")).
			Width(340).
			MaxWidthPercent(90).
			Padding(12, 14).
			Gap(10).
			Background(spec.ComposerBg).
			Border(1, t.Border).
			Radius(10).
			Children(func() {
				ui.Text(c, m.MergeBackPopoverTitle()).FontSize(13).Bold().TextColor(t.Text)
				ui.Text(c, m.MergeBackTargetLabel(parentTitle)).
					FontSize(12).
					TextColor(t.TextMuted).
					SingleLine().
					TruncateMiddle()

				ui.Column(c).FillWidth().Gap(4).Children(func() {
					ui.Text(c, m.MergeBackNoteLabel()).FontSize(11).Bold().TextColor(t.TextMuted)
					noteInput := ui.TextInput(c.Key("merge-back-note-input"), &app.mergeBackNoteDraft).
						Bind(&app.mergeBackNoteHandle).
						Placeholder(m.MergeBackNotePlaceholder()).
						Label(m.MergeBackNoteLabel()).
						FillWidth().
						ReadOnly(busy).
						OnTextKey(func(k ui.TextKey) bool {
							if k.Key == ui.KeyEscape && k.Mods == 0 {
								if !busy {
									app.closeMergeBackPopover()
								}
								return true
							}
							if k.Key == ui.KeyEnter && k.Mods == 0 {
								if !busy {
									app.mergeBackNoteDraft = k.Text()
									app.mergeBackActiveThread(app.mergeBackNoteDraft, app.mergeBackStartTurn)
								}
								return true
							}
							return false
						})
					noteFocused := app.mergeBackNoteHandle.Focused(c)
					if noteInput.PressedInside() || (noteFocused && !app.mergeBackNoteWasFocused) {
						app.vim.SetMode(vim.ModeInsert)
						app.vim.SetContext(vim.CtxComposer)
					}
					app.mergeBackNoteWasFocused = noteFocused
					if noteInput.Changed() {
						app.mergeBackErr = ""
					}
				})

				ui.Checkbox(c.Key("chk-merge-back-start-turn"), &app.mergeBackStartTurn, m.MergeBackStartTurnLabel()).
					Disabled(busy)

				if app.mergeBackErr != "" {
					ui.Row(c.Key("merge-back-error")).
						Role(ui.RoleAlert).
						FillWidth().
						Padding(6, 8).
						Background(spec.BadgeDeletion.Alpha(0.10)).
						Border(1, spec.BadgeDeletion.Alpha(0.75)).
						Radius(6).
						Children(func() {
							ui.Text(c, "⚠ "+app.mergeBackErr).
								FontSize(11).
								TextColor(spec.BadgeDeletion).
								Grow(1).
								MinWidth(0)
						})
				}

				ui.Row(c).FillWidth().Gap(8).Justify(ui.End).AlignItems(ui.Center).Children(func() {
					if ui.Button(c.Key("btn-merge-back-cancel"), m.CommonCancel()).
						Disabled(busy).
						Padding(4, 10).
						Clicked() && !busy {
						app.closeMergeBackPopover()
					}
					confirmLbl := m.MergeBackConfirmBtn()
					if busy {
						confirmLbl = m.MergeBackSubmittingBtn()
					}
					if ui.PrimaryButton(c.Key("btn-merge-back-confirm"), confirmLbl).
						Disabled(busy).
						Padding(4, 12).
						Clicked() && !busy {
						app.mergeBackActiveThread(app.mergeBackNoteDraft, app.mergeBackStartTurn)
					}
				})
			})
	})
	if pop.Dismissed() {
		if busy {
			app.mergeBackPopoverOpen = true
		} else {
			app.mergeBackErr = ""
			app.mergeBackNoteWasFocused = false
			if app.vim.Mode() != vim.ModeNormal {
				app.returnToNormalFocus(vim.CtxChat)
			}
		}
	}
}

// -----------------------------------------------------------------------------
// Harness Switcher Modal Overlay
// -----------------------------------------------------------------------------

func (app *App) renderHarnessSwitcherModal(c *ui.Context, spec ThemeSpec) {
	if !app.harnessSwitcherOpen || app.securityAlert != nil {
		return
	}
	th := app.activeThread()
	if th == nil {
		app.harnessSwitcherOpen = false
		return
	}
	t := c.Theme()
	m := app.msgs()
	busy := app.harnessSwitchInFlight

	dlg := ui.DialogBase(c, &app.harnessSwitcherOpen, func(backdrop, panel ui.Element) {
		backdrop.Background(spec.Tokens.BackdropScrim).Padding(24)
		panel.Key("harness-switcher-panel").
			Role(ui.RoleDialog).
			Label(m.HarnessSwitcherTitle()).
			Width(460).
			MaxWidthPercent(92).
			MaxHeightPercent(86).
			Padding(18).
			Gap(12).
			Background(spec.ComposerBg).
			Border(1, spec.Tokens.HairlineBorder).
			Radius(RadiusComposer).
			Shadow(0, 12, 32, 0, spec.Tokens.ModalShadow).
			Children(func() {
				ui.Row(c).FillWidth().AlignItems(ui.Start).Gap(10).Children(func() {
					ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
						ui.Text(c, m.HarnessSwitcherTitle()).FontSize(15).Bold().TextColor(t.Text)
						ui.Text(c, m.HarnessSwitcherSubtitle()).FontSize(12).TextColor(t.TextMuted)
					})
					closeBtn := ui.Button(c.Key("btn-harness-switcher-close"), "✕").
						Role(ui.RoleButton).
						Label(m.CommonClose()).
						MinWidth(32).
						MinHeight(32).
						Disabled(busy).
						TextColor(t.TextMuted).
						Padding(4, 8)
					if closeBtn.Hovered() && !busy {
						closeBtn.Background(t.SurfaceHover).TextColor(t.Text)
					}
					if closeBtn.Clicked() && !busy {
						app.closeHarnessSwitcher()
					}
				})

				ui.Column(c.Key("harness-switcher-list")).FillWidth().Gap(6).Children(func() {
					for _, hk := range structuredHarnesses {
						hk := hk
						selectable, available, displayName := app.harnessOptionStatus(th.HostID, hk)
						isCurrent := th.Harness == hk
						rowDisabled := busy || (!selectable && !isCurrent)
						row := ui.Row(c.Key("harness-opt-"+string(hk))).
							Role(ui.RoleButton).
							Label(string(hk)).
							Focusable().
							Disabled(rowDisabled).
							FillWidth().
							Padding(10, 12).
							Gap(10).
							Radius(8).
							AlignItems(ui.Center)
						if !rowDisabled {
							row.Cursor(ui.CursorPointer)
						}
						if isCurrent {
							row.Background(t.SurfaceHover).Border(1, t.Accent)
						} else if row.Hovered() && selectable && !busy {
							row.Background(t.SurfaceHover).Border(1, t.Border)
						} else {
							row.Background(t.Surface).Border(1, t.Border)
						}
						if row.Clicked() && !rowDisabled {
							app.switchActiveThreadHarness(hk)
						}
						row.Children(func() {
							dotCol := t.TextMuted
							if isCurrent {
								dotCol = t.Accent
							} else if available {
								dotCol = spec.BadgeSuccess
							}
							ui.Text(c, "●").FontSize(10).TextColor(dotCol)
							nameCol := t.Text
							if !available && !isCurrent {
								nameCol = t.TextMuted
							}
							ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
								ui.Text(c, string(hk)).FontSize(13).Bold().TextColor(nameCol)
								if displayName != string(hk) {
									ui.Text(c, displayName).FontSize(11).TextColor(t.TextMuted).SingleLine()
								}
							})
							if isCurrent {
								ui.Text(c, m.HarnessStatusCurrent()).
									FontSize(10).
									Bold().
									TextColor(t.Accent).
									Background(t.Accent.Alpha(0.14)).
									Padding(2, 7).
									Radius(999)
							} else if available {
								ui.Text(c, m.HarnessHandoffHint()).
									FontSize(10).
									TextColor(t.TextMuted).
									Background(spec.SidebarBg).
									Padding(2, 7).
									Radius(999)
								ui.Text(c, m.HarnessStatusAvailable()).
									FontSize(10).
									Bold().
									TextColor(spec.BadgeSuccess).
									Background(spec.BadgeSuccess.Alpha(0.14)).
									Padding(2, 7).
									Radius(999)
							} else {
								ui.Text(c, m.HarnessStatusUnavailable()).
									FontSize(10).
									TextColor(t.TextMuted).
									Background(spec.SidebarBg).
									Padding(2, 7).
									Radius(999)
							}
						})
					}
				})

				if busy {
					ui.Row(c.Key("harness-switcher-status")).
						Role(ui.RoleStatus).
						FillWidth().
						Padding(6, 10).
						Background(t.Accent.Alpha(0.14)).
						Radius(8).
						Children(func() {
							ui.Text(c, m.HarnessSwitchingStatus()).
								FontSize(12).
								Bold().
								TextColor(t.Accent)
						})
				}

				if app.harnessSwitcherErr != "" {
					ui.Row(c.Key("harness-switcher-error")).
						Role(ui.RoleAlert).
						FillWidth().
						Padding(8, 10).
						Gap(8).
						AlignItems(ui.Center).
						Background(spec.BadgeDeletion.Alpha(0.10)).
						Border(1, spec.BadgeDeletion.Alpha(0.75)).
						Radius(8).
						Children(func() {
							ui.Text(c, "⚠ "+app.harnessSwitcherErr).
								FontSize(12).
								TextColor(spec.BadgeDeletion).
								Grow(1).
								MinWidth(0)
						})
				}
			})
	})
	if dlg.Dismissed() {
		if busy {
			app.harnessSwitcherOpen = true
		} else {
			app.harnessSwitcherErr = ""
			app.returnToNormalFocus(vim.CtxChat)
		}
	}
}

// -----------------------------------------------------------------------------
// Worktree Switcher Modal Overlay
// -----------------------------------------------------------------------------

func (app *App) renderWorktreeSwitcherModal(c *ui.Context, spec ThemeSpec) {
	if !app.worktreeSwitcherOpen || app.securityAlert != nil {
		return
	}
	th := app.activeThread()
	if th == nil {
		app.worktreeSwitcherOpen = false
		return
	}
	t := c.Theme()
	m := app.msgs()
	busy := app.worktreeMoveInFlight
	wts := app.projectWorktreesForThread(th)
	curWTKey := canonicalWorktreeKey(th.ProjectID, th.WorktreeID, wts)
	_, winH := c.Size()
	scrollMaxH := float32(260)
	if winH > 0 {
		scrollMaxH = min(float32(260), max(float32(120), winH*0.86-260))
	}

	dlg := ui.DialogBase(c, &app.worktreeSwitcherOpen, func(backdrop, panel ui.Element) {
		backdrop.Background(spec.Tokens.BackdropScrim).Padding(24)
		panel.Key("worktree-switcher-panel").
			Role(ui.RoleDialog).
			Label(m.WorktreeSwitcherTitle()).
			Width(520).
			MaxWidthPercent(92).
			MaxHeightPercent(86).
			Padding(18).
			Gap(12).
			Background(spec.ComposerBg).
			Border(1, spec.Tokens.HairlineBorder).
			Radius(RadiusComposer).
			Shadow(0, 12, 32, 0, spec.Tokens.ModalShadow).
			Children(func() {
				ui.Row(c).Shrink(0).FillWidth().AlignItems(ui.Start).Gap(10).Children(func() {
					ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
						ui.Text(c, m.WorktreeSwitcherTitle()).FontSize(15).Bold().TextColor(t.Text)
						ui.Text(c, m.WorktreeSwitcherSubtitle()).FontSize(12).TextColor(t.TextMuted)
					})
					closeBtn := ui.Button(c.Key("btn-wt-switcher-close"), "✕").
						Role(ui.RoleButton).
						Label(m.CommonClose()).
						MinWidth(32).
						MinHeight(32).
						Disabled(busy).
						TextColor(t.TextMuted).
						Padding(4, 8)
					if closeBtn.Hovered() && !busy {
						closeBtn.Background(t.SurfaceHover).TextColor(t.Text)
					}
					if closeBtn.Clicked() && !busy {
						app.closeWorktreeSwitcher()
					}
				})

				ui.Scroll(c.Key("worktree-switcher-scroll")).
					FillWidth().
					Grow(1).
					MinHeight(0).
					MaxHeight(scrollMaxH).
					Children(func() {
						ui.Column(c).FillWidth().Gap(6).Children(func() {
							for _, wt := range wts {
								wt := wt
								isCurrent := canonicalWorktreeKey(th.ProjectID, wt.ID, wts) == curWTKey
								shared := app.worktreeSessionCount(th.ProjectID, wt.ID)
								rowLabel := wt.Name
								if wt.Branch != "" {
									rowLabel = wt.Name + " · " + wt.Branch
								}
								row := ui.Row(c.Key("wt-opt-"+wt.ID)).
									Role(ui.RoleButton).
									Label(rowLabel).
									Focusable().
									Disabled(busy).
									FillWidth().
									Padding(9, 12).
									Gap(8).
									Radius(8).
									AlignItems(ui.Center)
								if !busy {
									row.Cursor(ui.CursorPointer)
								}
								if isCurrent {
									row.Background(t.SurfaceHover).Border(1, t.Accent)
								} else if row.Hovered() && !busy {
									row.Background(t.SurfaceHover).Border(1, t.Border)
								} else {
									row.Background(t.Surface).Border(1, t.Border)
								}
								if row.Clicked() && !busy {
									app.moveActiveThreadWorktree(wt.ID, false, "")
								}
								row.Children(func() {
									ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
										ui.Row(c).AlignItems(ui.Center).Gap(6).Wrap().Children(func() {
											ui.Text(c, "⊞ "+wt.Name).FontSize(13).Bold().TextColor(t.Text)
											if wt.Branch != "" {
												ui.Text(c, "⎇ "+wt.Branch).FontSize(11).TextColor(t.Accent)
											}
											if wt.IsMain {
												ui.Text(c, m.WorktreeBadgeMain()).
													FontSize(10).
													TextColor(t.TextMuted).
													Background(spec.SidebarBg).
													Padding(1, 5).
													Radius(4)
											}
										})
										if wt.Path != "" {
											ui.Text(c, wt.Path).
												FontSize(11).
												SingleLine().
												TruncateMiddle().
												MinWidth(0).
												TextColor(t.TextMuted)
										}
									})
									if shared > 0 {
										ui.Text(c, m.WorktreeSharedCount(shared)).
											FontSize(10).
											TextColor(t.TextMuted).
											Background(spec.SidebarBg).
											Padding(2, 6).
											Radius(999)
									}
									if isCurrent {
										ui.Text(c, m.HarnessStatusCurrent()).
											FontSize(10).
											Bold().
											TextColor(t.Accent).
											Background(t.Accent.Alpha(0.14)).
											Padding(2, 7).
											Radius(999)
									}
								})
							}
						})
					})

				if app.worktreeSwitcherErr != "" {
					ui.Row(c.Key("worktree-switcher-error")).
						Role(ui.RoleAlert).
						Shrink(0).
						FillWidth().
						Padding(8, 10).
						Gap(8).
						AlignItems(ui.Center).
						Background(spec.BadgeDeletion.Alpha(0.10)).
						Border(1, spec.BadgeDeletion.Alpha(0.75)).
						Radius(8).
						Children(func() {
							ui.Text(c, "⚠ "+app.worktreeSwitcherErr).
								FontSize(12).
								TextColor(spec.BadgeDeletion).
								Grow(1).
								MinWidth(0)
						})
				}

				// + New Worktree creator row
				ui.Column(c.Key("wt-new-section")).
					Shrink(0).
					FillWidth().
					Padding(12).
					Gap(8).
					Background(t.Surface).
					Border(1, t.Border).
					Radius(8).
					Children(func() {
						ui.Text(c, m.WorktreeNewSectionTitle()).FontSize(12).Bold().TextColor(t.Text)
						ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
							branchInp := ui.TextInput(c.Key("wt-new-branch-input"), &app.worktreeNewBranchDraft).
								Placeholder(m.WorktreeNewBranchPlaceholder()).
								Label(m.WorktreeNewBranchPlaceholder()).
								Grow(1).
								ReadOnly(busy).
								OnTextKey(func(k ui.TextKey) bool {
									if k.Key == ui.KeyEscape && k.Mods == 0 {
										if !busy {
											app.closeWorktreeSwitcher()
										}
										return true
									}
									if k.Key == ui.KeyEnter && k.Mods == 0 {
										if !busy {
											app.worktreeNewBranchDraft = k.Text()
											app.moveActiveThreadWorktree("", true, app.worktreeNewBranchDraft)
										}
										return true
									}
									return false
								})
							if branchInp.Changed() {
								app.worktreeSwitcherErr = ""
							}
							createLbl := m.WorktreeNewCreateBtn()
							if busy {
								createLbl = m.WorktreeMovingStatus()
							}
							if ui.PrimaryButton(c.Key("btn-wt-create-move"), createLbl).
								Disabled(busy).
								Padding(5, 12).
								Clicked() && !busy {
								app.moveActiveThreadWorktree("", true, app.worktreeNewBranchDraft)
							}
						})
					})
			})
	})
	if dlg.Dismissed() {
		if busy {
			app.worktreeSwitcherOpen = true
		} else {
			app.worktreeNewBranchDraft = ""
			app.worktreeSwitcherErr = ""
			app.returnToNormalFocus(vim.CtxChat)
		}
	}
}
