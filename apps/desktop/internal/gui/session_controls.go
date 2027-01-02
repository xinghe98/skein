package gui

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
)

type pendingToastItem struct {
	Text    string
	IsError bool
	Tone    ToastTone
}

func isStructuredHarness(k protocol.HarnessKind) bool {
	return protocol.IsStructuredHarness(k)
}

func isStructuredHarnessInfo(hi protocol.HarnessInfo) bool {
	kind := protocol.NormalizeHarnessKind(string(hi.Kind))
	return kind != "" && kind != protocol.HarnessPTY
}

func harnessInfoOrder(hi protocol.HarnessInfo) int {
	if hi.Order > 0 {
		return hi.Order
	}
	return protocol.HarnessOrder(hi.Kind)
}

func harnessInfoShortLabel(hi protocol.HarnessInfo) string {
	if s := strings.TrimSpace(hi.ShortLabel); s != "" {
		return s
	}
	if desc, ok := protocol.LookupHarnessDescriptor(hi.Kind); ok && strings.TrimSpace(desc.ShortLabel) != "" {
		return desc.ShortLabel
	}
	if s := strings.TrimSpace(hi.DisplayName); s != "" {
		return s
	}
	if s := protocol.HarnessShortLabel(hi.Kind); s != "" {
		return s
	}
	return strings.TrimSpace(string(hi.Kind))
}

func harnessInfoDisplayName(hi protocol.HarnessInfo) string {
	if s := strings.TrimSpace(hi.DisplayName); s != "" {
		return s
	}
	if s := strings.TrimSpace(hi.ShortLabel); s != "" {
		return s
	}
	if s := protocol.HarnessDisplayName(hi.Kind); s != "" {
		return s
	}
	return strings.TrimSpace(string(hi.Kind))
}

func harnessInfoBrand(hi protocol.HarnessInfo) protocol.BrandID {
	if hi.Brand != "" {
		return hi.Brand
	}
	return protocol.ResolveHarnessBrand(hi.Kind)
}

func (app *App) isKnownStructuredHarness(k protocol.HarnessKind) bool {
	norm := protocol.NormalizeHarnessKind(string(k))
	if norm == "" || norm == protocol.HarnessPTY {
		return false
	}
	if protocol.IsStructuredHarness(norm) {
		return true
	}
	if app == nil {
		return false
	}
	for _, hs := range app.hosts {
		for _, hi := range hs.Harnesses {
			if isStructuredHarnessInfo(hi) && protocol.NormalizeHarnessKind(string(hi.Kind)) == norm {
				return true
			}
		}
		for _, st := range hs.HarnessUpgrades {
			if stKind := protocol.NormalizeHarnessKind(string(st.Kind)); stKind != "" && stKind != protocol.HarnessPTY && stKind == norm {
				return true
			}
		}
	}
	for _, hs := range app.hostMap {
		for _, hi := range hs.Harnesses {
			if isStructuredHarnessInfo(hi) && protocol.NormalizeHarnessKind(string(hi.Kind)) == norm {
				return true
			}
		}
		for _, st := range hs.HarnessUpgrades {
			if stKind := protocol.NormalizeHarnessKind(string(st.Kind)); stKind != "" && stKind != protocol.HarnessPTY && stKind == norm {
				return true
			}
		}
	}
	return false
}

func (app *App) lookupHostHarnessInfo(hostID string, kind protocol.HarnessKind) (protocol.HarnessInfo, bool) {
	norm := protocol.NormalizeHarnessKind(string(kind))
	if norm == "" || app == nil {
		return protocol.HarnessInfo{}, false
	}
	if hs, ok := app.hostStateForID(hostID); ok {
		for _, hi := range hs.Harnesses {
			if protocol.NormalizeHarnessKind(string(hi.Kind)) == norm {
				return hi, true
			}
		}
	}
	for _, hs := range app.hosts {
		for _, hi := range hs.Harnesses {
			if protocol.NormalizeHarnessKind(string(hi.Kind)) == norm {
				return hi, true
			}
		}
	}
	for _, hs := range app.hostMap {
		for _, hi := range hs.Harnesses {
			if protocol.NormalizeHarnessKind(string(hi.Kind)) == norm {
				return hi, true
			}
		}
	}
	return protocol.HarnessInfo{}, false
}

func (app *App) harnessShortLabel(hostID string, kind protocol.HarnessKind) string {
	if hi, ok := app.lookupHostHarnessInfo(hostID, kind); ok {
		if label := harnessInfoShortLabel(hi); label != "" {
			return label
		}
	}
	if s := protocol.HarnessShortLabel(kind); s != "" {
		return s
	}
	return strings.TrimSpace(string(kind))
}

func (app *App) harnessBrand(hostID string, kind protocol.HarnessKind) protocol.BrandID {
	if hi, ok := app.lookupHostHarnessInfo(hostID, kind); ok {
		if b := harnessInfoBrand(hi); b != "" {
			return b
		}
	}
	return protocol.ResolveHarnessBrand(kind)
}

func (app *App) harnessOrder(hostID string, kind protocol.HarnessKind) int {
	if hi, ok := app.lookupHostHarnessInfo(hostID, kind); ok {
		return harnessInfoOrder(hi)
	}
	return protocol.HarnessOrder(kind)
}

// orderedStructuredHarnessesForHost merges every non-PTY HarnessInfo reported by
// hostID with any remaining canonical protocol.StructuredHarnessDescriptors() as
// unavailable placeholders, sorted stably by (Order, Kind).
func (app *App) orderedStructuredHarnessesForHost(hostID string) []protocol.HarnessInfo {
	hs, hasHost := app.hostStateForID(hostID)
	// Pure offline smoke mode (no pool attached and no host records): use demo fixtures.
	if app.pool == nil && !hasHost && len(app.hosts) == 0 {
		return seedOfflineSmokeHarnesses()
	}

	descriptors := protocol.StructuredHarnessDescriptors()
	byKind := make(map[protocol.HarnessKind]protocol.HarnessInfo, len(descriptors)+len(hs.Harnesses))
	for _, desc := range descriptors {
		byKind[desc.Kind] = protocol.HarnessInfo{
			Kind:        desc.Kind,
			DisplayName: desc.ShortLabel,
			ShortLabel:  desc.ShortLabel,
			Brand:       desc.Brand,
			Order:       desc.Order,
			Available:   false,
		}
	}

	if hasHost && len(hs.Harnesses) > 0 {
		for _, hi := range hs.Harnesses {
			if !isStructuredHarnessInfo(hi) {
				continue
			}
			kind := protocol.NormalizeHarnessKind(string(hi.Kind))
			hi.Kind = kind
			prev, hasPrev := byKind[kind]
			if strings.TrimSpace(hi.DisplayName) == "" {
				switch {
				case strings.TrimSpace(hi.ShortLabel) != "":
					hi.DisplayName = strings.TrimSpace(hi.ShortLabel)
				case hasPrev && strings.TrimSpace(prev.DisplayName) != "":
					hi.DisplayName = prev.DisplayName
				default:
					hi.DisplayName = protocol.HarnessShortLabel(kind)
				}
			}
			if strings.TrimSpace(hi.ShortLabel) == "" {
				switch {
				case hasPrev && strings.TrimSpace(prev.ShortLabel) != "":
					hi.ShortLabel = prev.ShortLabel
				default:
					hi.ShortLabel = harnessInfoShortLabel(hi)
				}
			}
			if hi.Brand == "" {
				if hasPrev && prev.Brand != "" {
					hi.Brand = prev.Brand
				} else {
					hi.Brand = protocol.ResolveHarnessBrand(kind)
				}
			}
			if hi.Order == 0 {
				if hasPrev && prev.Order > 0 {
					hi.Order = prev.Order
				} else {
					hi.Order = protocol.HarnessOrder(kind)
				}
			}
			byKind[kind] = hi
		}
	}

	out := make([]protocol.HarnessInfo, 0, len(byKind))
	for _, hi := range byKind {
		out = append(out, hi)
	}
	sort.Slice(out, func(i, j int) bool {
		oi, oj := harnessInfoOrder(out[i]), harnessInfoOrder(out[j])
		if oi != oj {
			return oi < oj
		}
		return out[i].Kind < out[j].Kind
	})
	return out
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
	return protocol.HarnessDefaultModelHint(k)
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
	if app.isKnownStructuredHarness(app.preferredHarness) {
		return app.preferredHarness
	}
	if cfgDefault := protocol.HarnessKind(strings.TrimSpace(app.defaultHarness)); app.isKnownStructuredHarness(cfgDefault) {
		return cfgDefault
	}
	if th := app.activeThread(); th != nil && app.isKnownStructuredHarness(th.Harness) {
		return th.Harness
	}
	if hs, ok := app.hostStateForID(hostID); ok {
		for _, hi := range hs.Harnesses {
			if hi.Available && isStructuredHarnessInfo(hi) {
				return protocol.NormalizeHarnessKind(string(hi.Kind))
			}
		}
	}
	if canonical := protocol.CanonicalStructuredHarnesses(); len(canonical) > 0 {
		return canonical[0]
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
	return isThreadRunningItem(th)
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
		total, _, hasSessions := app.pool.ProjectWorktreeSessionCounts(projectID, trimmedWT)
		if app.usingLivePool || hasSessions {
			return total
		}
	}
	pg := app.projectByID(projectID)
	if pg == nil {
		return 0
	}
	targetKey := canonicalWorktreeKey(projectID, trimmedWT, pg.Worktrees)
	count := 0
	for _, th := range pg.Threads {
		if th == nil || th.Ephemeral {
			continue
		}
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
		if th == nil || th.Ephemeral {
			continue
		}
		key := canonicalWorktreeKey(pg.ID, th.WorktreeID, pg.Worktrees)
		counts[key]++
	}
	for _, th := range pg.Threads {
		if th == nil {
			continue
		}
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
			if item == nil || item.Ephemeral {
				continue
			}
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

func (app *App) enqueueToast(text string, isError bool) {
	tone := ToastToneNeutral
	if isError {
		tone = ToastToneDanger
	}
	app.enqueueToastTone(text, tone)
}

func (app *App) enqueueToastTone(text string, tone ToastTone) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return
	}
	app.poolMu.Lock()
	app.pendingToasts = append(app.pendingToasts, pendingToastItem{
		Text:    trimmed,
		IsError: tone == ToastToneDanger,
		Tone:    tone,
	})
	app.poolMu.Unlock()
}

// -----------------------------------------------------------------------------
// In-Place Harness Switch, Worktree Selection & Env Mode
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
	if th := app.activeThread(); th != nil && app.isKnownStructuredHarness(th.Harness) {
		return th.Harness
	}
	return app.resolveNewThreadHarness(app.effectiveComposerHostID())
}

func (app *App) openHarnessSwitcher() {
	app.openModelPicker()
}

func (app *App) closeHarnessSwitcher() {
	app.closeModelPicker()
}

func (app *App) switchActiveThreadHarness(target protocol.HarnessKind) {
	app.switchActiveThreadHarnessWithModel(target, "", "")
}

func (app *App) switchActiveThreadHarnessWithModel(target protocol.HarnessKind, modelID, effort string) {
	if app.harnessSwitchInFlight || app.sessionCreateInFlight || !app.isKnownStructuredHarness(target) {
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
			if ensureBool(&app.modelPickerOpen).Peek() {
				app.harnessSwitcherErr = reason
				app.notifyOverlay()
			} else {
				app.showToastError(reason)
			}
			return
		}
		hostID := app.effectiveComposerHostID()
		if selectable, _, _ := app.harnessOptionStatus(hostID, target); !selectable {
			reason := app.msgs().ErrHarnessUnavailable(string(target))
			if ensureBool(&app.modelPickerOpen).Peek() {
				app.harnessSwitcherErr = reason
				app.notifyOverlay()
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
		if ensureBool(&app.modelPickerOpen).Peek() {
			app.finishModelPickerSelection(target, app.draftModel)
		} else if app.vim.Mode() == vim.ModeOverlay {
			app.returnFocusFromComposerPopover()
		}
		app.notifyComposer()
		app.notifyOverlay()
		app.showToastSuccess(app.msgs().ToastHarnessSelected(string(target)))
		return
	}
	if th.Harness == target && (modelID == "" || modelID == th.ModelLabel) && (effort == "" || strings.EqualFold(effort, th.ReasoningEffort)) {
		if ensureBool(&app.modelPickerOpen).Peek() {
			resolvedID := modelID
			if resolvedID == "" {
				resolvedID = th.ModelLabel
			}
			app.finishModelPickerSelection(target, resolvedID)
		} else if app.vim.Mode() == vim.ModeOverlay {
			app.returnFocusFromComposerPopover()
		}
		return
	}

	if reason := app.threadControlBlockedReason(th); reason != "" {
		if ensureBool(&app.modelPickerOpen).Peek() {
			app.harnessSwitcherErr = reason
			app.notifyOverlay()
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
			if ensureBool(&app.modelPickerOpen).Peek() {
				app.harnessSwitcherErr = errMsg
				app.notifyOverlay()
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
		app.notifyComposer()
		app.notifyOverlay()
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
				app.pendingHarnessSessionID = sessID
				app.pendingHarnessErr = ""
				app.pendingToasts = append(app.pendingToasts, pendingToastItem{
					Text:    successMsg,
					IsError: false,
					Tone:    ToastToneSuccess,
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
	app.clearThreadSessionErrorLocal(th)
	app.preferredHarness = target
	if modelID != "" || effort != "" {
		app.setDefaultModelPreference(target, th.ModelLabel, th.ReasoningEffort)
	}
	if ensureBool(&app.modelPickerOpen).Peek() {
		app.finishModelPickerSelection(target, th.ModelLabel)
	} else if app.vim.Mode() == vim.ModeOverlay {
		app.returnFocusFromComposerPopover()
	}
	app.notifyComposer()
	app.notifySidebar()
	app.notifyTimeline()
	app.notifyOverlay()
	app.showToastSuccess(successMsg)
}

func (app *App) openWorktreeSwitcher() {
	app.openWherePopover()
}

func (app *App) closeWorktreeSwitcher() {
	app.closeWherePopover()
}

func (app *App) moveActiveThreadWorktree(worktreeID string, createNew bool, branch string) {
	if !app.activeProjectIsGit() {
		return
	}
	if app.worktreeMoveInFlight || app.sessionCreateInFlight {
		return
	}
	th := app.activeThread()
	trimmedID := strings.TrimSpace(worktreeID)
	trimmedBranch := strings.TrimSpace(branch)
	if createNew && trimmedBranch == "" && ensureBool(&app.wherePopoverOpen).Peek() {
		app.worktreeMoveTargetRowKey = ""
		app.openWhereCreateSubmenu("")
		return
	}
	if th == nil {
		app.worktreeMoveTargetRowKey = ""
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
		app.notifyComposer()
		app.notifySidebar()
		app.notifyTimeline()
		app.notifyOverlay()
		return
	}
	wts := app.projectWorktreesForThread(th)
	if !createNew && (trimmedID == "" || canonicalWorktreeKey(th.ProjectID, trimmedID, wts) == canonicalWorktreeKey(th.ProjectID, th.WorktreeID, wts)) {
		app.worktreeMoveTargetRowKey = ""
		if ensureBool(&app.wherePopoverOpen).Peek() {
			app.closeWherePopover()
		} else if app.vim.Mode() == vim.ModeOverlay {
			app.returnFocusFromComposerPopover()
		}
		return
	}

	if reason := app.threadControlBlockedReason(th); reason != "" {
		app.worktreeMoveTargetRowKey = ""
		if ensureBool(&app.wherePopoverOpen).Peek() {
			app.worktreeSwitcherErr = reason
			app.notifyOverlay()
		} else {
			app.showToastError(reason)
		}
		return
	}

	m := app.msgs()
	baseBranch := app.resolveMergeTargetBranch(th)

	if app.pool != nil {
		if !app.hasLivePoolHost(th.HostID) {
			app.worktreeMoveTargetRowKey = ""
			errMsg := m.RemoteHostDisconnectedErr()
			if ensureBool(&app.wherePopoverOpen).Peek() {
				app.worktreeSwitcherErr = errMsg
				app.notifyOverlay()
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
					targetBranchHint = strings.TrimSpace(wt.Branch)
					if targetBranchHint == "" {
						targetBranchHint = strings.TrimSpace(wt.Name)
					}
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
		app.worktreeMoveCreating = createNew
		app.worktreeMoveTargetBranch = targetBranchHint
		if app.worktreeMoveTargetRowKey == "" && !createNew && trimmedID != "" {
			app.worktreeMoveTargetRowKey = "wt-" + trimmedID
		}
		app.notifyComposer()
		app.notifyOverlay()
		app.bgWG.Add(1)
		go func() {
			defer app.bgWG.Done()
			ctx, cancel := context.WithTimeout(app.bgCtx, 45*time.Second)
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
				toastText := m.ToastWorktreeMoved(movedBranch)
				if createNew {
					toastText = m.ToastWorktreeCreated(movedBranch)
				}
				app.pendingToasts = append(app.pendingToasts, pendingToastItem{
					Text:    toastText,
					IsError: false,
					Tone:    ToastToneSuccess,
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
		wtName := wtID
		if branchName != "" {
			wtName = branchName
		}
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
	app.worktreeMoveTargetRowKey = ""
	if ensureBool(&app.wherePopoverOpen).Peek() {
		app.closeWherePopover()
	} else if app.vim.Mode() == vim.ModeOverlay {
		app.returnFocusFromComposerPopover()
	}
	app.notifyComposer()
	app.notifySidebar()
	app.notifyTimeline()
	app.notifyDiff()
	app.notifyOverlay()
	toastText := m.ToastWorktreeMoved(th.BranchName)
	if createNew {
		toastText = m.ToastWorktreeCreated(th.BranchName)
	}
	app.showToastSuccess(toastText)
}

func (app *App) toggleEnvMode() {
	next := "worktree"
	if normalizeEnvMode(app.envMode) == "worktree" {
		next = "local"
	}
	app.setDefaultEnvModePreference(next)
	app.notifyTimeline()
	m := app.msgs()
	lbl := m.EnvModeLocal()
	if next == "worktree" {
		lbl = m.EnvModeWorktree()
	}
	app.showToastInfo(m.ToastEnvModeChanged(lbl))
}
