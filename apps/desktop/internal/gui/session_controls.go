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

func (app *App) effectiveComposerHostID() string {
	if th := app.activeThread(); th != nil && th.HostID != "" {
		return app.resolvePoolHostID(th.HostID)
	}
	if pg := app.activeProject(); pg != nil && pg.HostID != "" {
		return app.resolvePoolHostID(pg.HostID)
	}
	return app.activeHostID()
}

func (app *App) effectiveComposerHarness() protocol.HarnessKind {
	if th := app.activeThread(); th != nil && isStructuredHarness(th.Harness) {
		return th.Harness
	}
	return app.resolveNewThreadHarness(app.effectiveComposerHostID())
}

func (app *App) openHarnessSwitcher() {
	app.openModelPicker(true)
}

func (app *App) closeHarnessSwitcher() {
	app.closeModelPicker()
}

func (app *App) switchActiveThreadHarness(target protocol.HarnessKind) {
	app.switchActiveThreadHarnessWithModel(target, "", "")
}

func (app *App) switchActiveThreadHarnessWithModel(target protocol.HarnessKind, modelID, effort string) {
	if app.harnessSwitchInFlight || app.sessionCreateInFlight || !isStructuredHarness(target) {
		return
	}
	modelID = strings.TrimSpace(modelID)
	effort = strings.ToLower(strings.TrimSpace(effort))
	th := app.activeThread()
	if th == nil {
		if app.activeProject() == nil {
			return
		}
		if app.isActiveHostSyncing() {
			reason := app.msgs().TooltipSyncingBlocked()
			if app.modelPickerOpen {
				app.harnessSwitcherErr = reason
			} else {
				app.showToastError(reason)
			}
			return
		}
		hostID := app.effectiveComposerHostID()
		if selectable, _, _ := app.harnessOptionStatus(hostID, target); !selectable {
			reason := app.msgs().ErrHarnessUnavailable(string(target))
			if app.modelPickerOpen {
				app.harnessSwitcherErr = reason
			} else {
				app.showToastError(reason)
			}
			return
		}
		app.preferredHarness = target
		resolvedModel := modelID
		if resolvedModel == "" {
			resolvedModel = app.resolveNewThreadModel(hostID, target)
		}
		app.draftModel = resolvedModel
		if effort != "" {
			app.draftEffort = effort
		} else {
			_, mod := app.resolveActiveModelInfo(nil)
			app.draftEffort = app.resolveEffectiveEffortFor(nil, mod)
		}
		app.setDefaultModelPreference(target, app.draftModel, app.draftEffort)
		if app.modelPickerOpen {
			app.closeModelPicker()
		} else if app.vim.Mode() == vim.ModeOverlay {
			app.returnToNormalFocus(vim.CtxChat)
		}
		app.showToast(app.msgs().ToastHarnessSelected(string(target)), false)
		return
	}
	if th.Harness == target && (modelID == "" || modelID == th.ModelLabel) && (effort == "" || strings.EqualFold(effort, th.ReasoningEffort)) {
		if app.modelPickerOpen {
			app.closeModelPicker()
		} else if app.vim.Mode() == vim.ModeOverlay {
			app.returnToNormalFocus(vim.CtxChat)
		}
		return
	}

	if reason := app.threadControlBlockedReason(th); reason != "" {
		if app.modelPickerOpen {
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
			if app.modelPickerOpen {
				app.harnessSwitcherErr = errMsg
			} else {
				app.showToastError(errMsg)
			}
			return
		}
		hostID := app.resolvePoolHostID(th.HostID)
		sessID := th.ID
		app.preferredHarness = target
		if modelID != "" || effort != "" {
			app.setDefaultModelPreference(target, modelID, effort)
		}
		app.harnessSwitcherErr = ""
		app.harnessSwitchInFlight = true
		app.bgWG.Add(1)
		go func() {
			defer app.bgWG.Done()
			ctx, cancel := context.WithTimeout(app.bgCtx, 25*time.Second)
			defer cancel()
			_, err := app.pool.SetSessionHarnessWithEffort(ctx, hostID, sessID, target, modelID, effort)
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
	if modelID != "" {
		th.ModelLabel = modelID
	} else {
		th.ModelLabel = defaultModelLabelForHarness(target, hs, ok)
	}
	if effort != "" {
		th.ReasoningEffort = effort
	} else {
		_, activeMod := app.resolveActiveModelInfo(th)
		th.ReasoningEffort = resolveEffectiveEffort(th, activeMod)
	}
	app.preferredHarness = target
	if modelID != "" || effort != "" {
		app.setDefaultModelPreference(target, th.ModelLabel, th.ReasoningEffort)
	}
	if app.modelPickerOpen {
		app.closeModelPicker()
	} else if app.vim.Mode() == vim.ModeOverlay {
		app.returnToNormalFocus(vim.CtxChat)
	}
	app.showToast(successMsg, false)
}

func (app *App) openWorktreeSwitcher() {
	app.openWherePopover()
}

func (app *App) closeWorktreeSwitcher() {
	app.closeWherePopover()
}

func (app *App) moveActiveThreadWorktree(worktreeID string, createNew bool, branch string) {
	if app.worktreeMoveInFlight || app.sessionCreateInFlight {
		return
	}
	th := app.activeThread()
	trimmedID := strings.TrimSpace(worktreeID)
	trimmedBranch := strings.TrimSpace(branch)
	if th == nil {
		pg := app.activeProject()
		if pg == nil {
			return
		}
		if createNew {
			app.draftWorktreeID = ""
			app.draftWorktreeBranch = trimmedBranch
			app.draftCreateWorktree = true
			app.setDefaultEnvModePreference("worktree")
		} else if trimmedID != "" {
			app.draftWorktreeID = trimmedID
			app.draftWorktreeBranch = ""
			app.draftCreateWorktree = false
			isMain := false
			for _, wt := range pg.Worktrees {
				if wt.ID == trimmedID {
					isMain = wt.IsMain
					break
				}
			}
			if isMain {
				app.setDefaultEnvModePreference("local")
			} else {
				app.setDefaultEnvModePreference("worktree")
			}
		}
		app.closeWherePopover()
		return
	}
	wts := app.projectWorktreesForThread(th)
	if !createNew && (trimmedID == "" || canonicalWorktreeKey(th.ProjectID, trimmedID, wts) == canonicalWorktreeKey(th.ProjectID, th.WorktreeID, wts)) {
		if app.wherePopoverOpen {
			app.closeWherePopover()
		} else if app.vim.Mode() == vim.ModeOverlay {
			app.returnToNormalFocus(vim.CtxChat)
		}
		return
	}

	if reason := app.threadControlBlockedReason(th); reason != "" {
		if app.wherePopoverOpen {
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
			if app.wherePopoverOpen {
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
				_, _ = app.pool.ListBranches(ctx, hostID, projID)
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
			pg.Branches = append(pg.Branches, protocol.BranchRef{
				Name:       branchName,
				WorktreeID: wtID,
			})
		}
		th.WorktreeID = wtID
		th.WorktreeName = wtName
		th.BranchName = branchName
		th.BaseBranch = baseBranch
		th.IsMainWorktree = false
		if th.SourceContext != nil {
			th.SourceContext.Branch = branchName
		}
	} else if pg != nil {
		for _, wt := range pg.Worktrees {
			if wt.ID == trimmedID {
				th.WorktreeID = wt.ID
				th.WorktreeName = wt.Name
				th.WorktreePath = wt.Path
				th.BranchName = wt.Branch
				th.BaseBranch = wt.BaseBranch
				th.IsMainWorktree = wt.IsMain
				if th.SourceContext != nil {
					th.SourceContext.Branch = wt.Branch
					th.SourceContext.WorktreePath = wt.Path
				}
				break
			}
		}
	}
	if pg != nil {
		recomputeProjectWorktreeCounts(pg)
	}
	if app.wherePopoverOpen {
		app.closeWherePopover()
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
						Transition(transitionInlineBanner()).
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
	if pop.Valid() {
		pop.Transition(transitionPopover())
	}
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
