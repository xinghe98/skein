package gui

import (
	"github.com/egoist/mygo/ui"
)

func (app *App) initSignals() {
	// Layer A: persistent split widths
	app.sidebarWidthSig = ui.NewSignal(app.sidebarWidth)
	app.rightPanelWidthSig = ui.NewSignal(app.rightPanelWidth)
	if app.terminalHeight == nil {
		app.terminalHeight = ui.NewSignal(float32(210))
	}

	// Layer B: modal / overlay / popover visibility signals
	app.pickerOpen = ui.NewSignal(false)
	app.remoteModalOpen = ui.NewSignal(false)
	app.archivedModalOpen = ui.NewSignal(false)
	app.projectModalOpen = ui.NewSignal(false)
	app.deleteConfirmOpen = ui.NewSignal(false)
	app.accessPopoverOpen = ui.NewSignal(false)
	app.wherePopoverOpen = ui.NewSignal(false)
	app.modelPickerOpen = ui.NewSignal(false)
	app.commitPopoverOpen = ui.NewSignal(false)
	app.sidebarHostPanelOpen = ui.NewSignal(false)
	app.sidebarGroupMenuOpen = ui.NewSignal(false)
	app.newThreadProjPickerOpen = ui.NewSignal(false)
	app.attachMenuOpen = ui.NewSignal(false)
	app.composerFileDragOver = ui.NewSignal(false)

	// Layer C: persistent text input signals (never recreated in render callbacks)
	app.bundleJSONDraft = ui.NewSignal("")
	app.archivedQuery = ui.NewSignal("")
	app.openProjDraft = ui.NewSignal("")
	app.remoteBrowseFilter = ui.NewSignal("")
	app.whereCreateBranchDraft = ui.NewSignal("")
	app.whereBranchQuery = ui.NewSignal("")
	app.whereProjectQuerySig = ui.NewSignal("")
	app.whereArmedSig = ui.NewSignal("")
	app.whereHighlightSig = ui.NewSignal("")
	app.newThreadProjQuery = ui.NewSignal("")
	app.newThreadProjHighlightSig = ui.NewSignal("")
	app.modelPickerQuery = ui.NewSignal("")
	app.settingsQuery = ui.NewSignal("")
	if app.editorCmdDraft == nil {
		app.editorCmdDraft = ui.NewSignal("nvim")
	}
	app.pickerQuery = ui.NewSignal("")
	app.commandDraft = ui.NewSignal("")
	app.timelineSearchQuery = ui.NewSignal("")
	app.sidebarQuery = ui.NewSignal("")
	app.commitMsgDraft = ui.NewSignal("")
	app.planNewStepDraft = ui.NewSignal("")
	app.keymapFilter = ui.NewSignal("")
	app.keymapEditSeq = ui.NewSignal("")
	app.titleEditDraft = ui.NewSignal("")
	app.artifactsQuery = ui.NewSignal("")
	app.memoryKeyDraft = ui.NewSignal("")
	app.memoryContentDraft = ui.NewSignal("")
	app.diffNoteDrafts = make(map[int]*ui.Signal[string])
	app.planStepDrafts = make(map[int]*ui.Signal[string])

	// Layer D: fine-grained domain revision signals
	app.activeThreadIDSig = ui.NewSignal("")
	app.focusedMsgIdxSig = ui.NewSignal(0)
	app.shellRev = ui.NewSignal(uint64(0))
	app.themeRev = ui.NewSignal(uint64(0))
	app.vimRev = ui.NewSignal(uint64(0))
	app.sidebarRev = ui.NewSignal(uint64(0))
	app.timelineRev = ui.NewSignal(uint64(0))
	app.timelineListRev = ui.NewSignal(uint64(0))
	app.composerRev = ui.NewSignal(uint64(0))
	app.diffRev = ui.NewSignal(uint64(0))
	app.planRev = ui.NewSignal(uint64(0))
	app.settingsRev = ui.NewSignal(uint64(0))
	app.overlayRev = ui.NewSignal(uint64(0))
	app.terminalRev = ui.NewSignal(uint64(0))
	app.pairingTickRev = ui.NewSignal(uint64(0))
	app.sidebarAgeTickRev = ui.NewSignal(uint64(0))
	app.usageRev = ui.NewSignal(uint64(0))
	app.archivedRev = ui.NewSignal(uint64(0))
	app.officeRev = ui.NewSignal(uint64(0))
}

func bumpRev(sig *ui.Signal[uint64]) {
	if sig == nil {
		return
	}
	sig.Set(sig.Peek() + 1)
}

func (app *App) disableAnimationsIfHeadless() {
	if app == nil || app.motionEnabled {
		return
	}
	app.uiCtxMu.Lock()
	c := app.uiCtx
	app.uiCtxMu.Unlock()
	if c != nil {
		c.DisableAnimations()
	}
}

func (app *App) bumpDomainRev(sig *ui.Signal[uint64]) {
	if app == nil || sig == nil {
		return
	}
	app.disableAnimationsIfHeadless()
	bumpRev(sig)
}

func (app *App) notifyShell()       { app.bumpDomainRev(app.shellRev) }
func (app *App) notifyTheme()       { app.bumpDomainRev(app.themeRev) }
func (app *App) notifyVim()         { app.bumpDomainRev(app.vimRev) }
func (app *App) notifySidebar() {
	app.syncActiveThreadIDSig()
	app.bumpDomainRev(app.sidebarRev)
}
func (app *App) notifyTimeline()     { app.bumpDomainRev(app.timelineRev) }
func (app *App) notifyTimelineList() { app.bumpDomainRev(app.timelineListRev) }
func (app *App) notifyComposer()     { app.bumpDomainRev(app.composerRev) }
func (app *App) notifyDiff()        { app.bumpDomainRev(app.diffRev) }
func (app *App) notifyPlan()        { app.bumpDomainRev(app.planRev) }
func (app *App) notifySettings()    { app.bumpDomainRev(app.settingsRev) }
func (app *App) notifyOverlay()     { app.bumpDomainRev(app.overlayRev) }
func (app *App) notifyTerminal()    { app.bumpDomainRev(app.terminalRev) }
func (app *App) notifyPairingTick()    { app.bumpDomainRev(app.pairingTickRev) }
func (app *App) notifySidebarAgeTick() { app.bumpDomainRev(app.sidebarAgeTickRev) }
func (app *App) notifyUsage()          { app.bumpDomainRev(app.usageRev) }
func (app *App) notifyArchived()    { app.bumpDomainRev(app.archivedRev) }
func (app *App) notifyOffice()      { app.bumpDomainRev(app.officeRev) }

func (app *App) notifyThreadSwitch(sidebarChanged bool) {
	if app == nil {
		return
	}
	app.disableAnimationsIfHeadless()
	app.syncActiveThreadIDSig()
	if sidebarChanged {
		bumpRev(app.sidebarRev)
	}
	bumpRev(app.timelineRev)
	bumpRev(app.timelineListRev)
	bumpRev(app.composerRev)
	bumpRev(app.diffRev)
	bumpRev(app.planRev)
	bumpRev(app.officeRev)
	bumpRev(app.vimRev)
}

func (app *App) notifyWorkspace() {
	if app == nil {
		return
	}
	app.disableAnimationsIfHeadless()
	app.syncActiveThreadIDSig()
	bumpRev(app.shellRev)
	bumpRev(app.sidebarRev)
	bumpRev(app.timelineRev)
	bumpRev(app.timelineListRev)
	bumpRev(app.composerRev)
	bumpRev(app.diffRev)
	bumpRev(app.planRev)
	bumpRev(app.officeRev)
	bumpRev(app.vimRev)
}

func (app *App) notifyAll() {
	if app == nil {
		return
	}
	app.disableAnimationsIfHeadless()
	app.syncActiveThreadIDSig()
	bumpRev(app.shellRev)
	bumpRev(app.themeRev)
	bumpRev(app.vimRev)
	bumpRev(app.sidebarRev)
	bumpRev(app.timelineRev)
	bumpRev(app.timelineListRev)
	bumpRev(app.composerRev)
	bumpRev(app.diffRev)
	bumpRev(app.planRev)
	bumpRev(app.settingsRev)
	bumpRev(app.overlayRev)
	bumpRev(app.terminalRev)
	bumpRev(app.pairingTickRev)
	bumpRev(app.sidebarAgeTickRev)
	bumpRev(app.usageRev)
	bumpRev(app.archivedRev)
	bumpRev(app.officeRev)
}

// diffNoteDraft returns the persistent text signal for an inline diff note.
func (app *App) diffNoteDraft(noteID int, initial string) *ui.Signal[string] {
	if app.diffNoteDrafts == nil {
		app.diffNoteDrafts = make(map[int]*ui.Signal[string])
	}
	sig, ok := app.diffNoteDrafts[noteID]
	if !ok {
		sig = ui.NewSignal(initial)
		app.diffNoteDrafts[noteID] = sig
	}
	return sig
}

// planStepDraft returns the persistent text signal for an editable plan step row.
func (app *App) planStepDraft(idx int, initial string) *ui.Signal[string] {
	if app.planStepDrafts == nil {
		app.planStepDrafts = make(map[int]*ui.Signal[string])
	}
	sig, ok := app.planStepDrafts[idx]
	if !ok {
		sig = ui.NewSignal(initial)
		app.planStepDrafts[idx] = sig
	}
	return sig
}

// postUI schedules fn on the UI goroutine, using win.Update for live windows
// and uiCtx.Post for headless ui.Tester instances.
func (app *App) postUI(fn func()) {
	_ = app.postUIScheduled(fn)
}

// postUIScheduled schedules fn on the UI goroutine and reports whether a live
// window or mounted headless ui.Context accepted the callback.
func (app *App) postUIScheduled(fn func()) bool {
	if app == nil || fn == nil {
		return false
	}
	if win := app.window(); win != nil {
		win.Update(fn)
		return true
	}
	app.uiCtxMu.Lock()
	c := app.uiCtx
	app.uiCtxMu.Unlock()
	if c != nil {
		c.Post(fn)
		return true
	}
	return false
}

// drainAllAsyncAndSync drains queued background outcomes on the UI goroutine
// and notifies affected reactive views.
func (app *App) drainAllAsyncAndSync() {
	if app == nil {
		return
	}
	app.flushExpiredPTYPrefix(app.clockNow())
	harnessSucceeded := app.drainPendingAsyncStateCore()
	app.drainPendingUsageResult()
	app.drainPendingArchivedResult()
	app.drainPendingOfficeResults()
	app.syncPendingRemoteAsyncResults()
	app.applyPendingPoolMergeResult()
	if harnessSucceeded && app.pool != nil {
		app.poolDirty.Store(true)
	}
	app.syncFromPoolIfNeeded()
	app.drainPendingUsageQuotasResult()
	app.drainPendingDiffParse()
	if harnessSucceeded {
		app.settleAsyncModelPickerSuccess()
	}
	app.ensureStandardComposerFocusReady()
}

func (app *App) ensureStandardComposerFocusReady() {
	if !app.hasAvailableComposerWorkspace() {
		app.standardWorkspaceReady = false
	} else if !app.standardWorkspaceReady && app.canAutoFocusStandardComposer() {
		app.standardWorkspaceReady = true
		app.enterComposerInsert("i")
	}
	if th := app.activeThread(); th != nil && len(th.Messages) > 0 {
		if app.focusedMsgIdx < 0 || app.focusedMsgIdx >= len(th.Messages) {
			app.setFocusedMsgIdx(len(th.Messages) - 1)
		}
	}
}

func (app *App) isNonModalTextFocused() bool {
	app.uiCtxMu.Lock()
	c := app.uiCtx
	app.uiCtxMu.Unlock()
	return c != nil && !app.modalRootHandle.Focused() && c.FocusTakesText()
}

// onSignalFall runs fn when sig transitions from true to false.
// Uses ui.Watch so fn runs outside tracked computations and may safely write signals.
func onSignalFall(sig *ui.Signal[bool], fn func()) {
	if sig == nil || fn == nil {
		return
	}
	ui.Watch(sig.Get, func(on, was bool) {
		if was && !on {
			fn()
		}
	})
}

func ensureBool(p **ui.Signal[bool]) *ui.Signal[bool] {
	if *p == nil {
		*p = ui.NewSignal(false)
	}
	return *p
}

func ensureString(p **ui.Signal[string]) *ui.Signal[string] {
	if *p == nil {
		*p = ui.NewSignal("")
	}
	return *p
}

func ensureFloat32(p **ui.Signal[float32]) *ui.Signal[float32] {
	if *p == nil {
		*p = ui.NewSignal(float32(0))
	}
	return *p
}

func ensureInt(p **ui.Signal[int]) *ui.Signal[int] {
	if *p == nil {
		*p = ui.NewSignal(0)
	}
	return *p
}

// setFocusedMsgIdx updates focusedMsgIdx and its dedicated fine-grained signal
// without bumping timelineRev so focus movement never invalidates message rows.
func (app *App) setFocusedMsgIdx(idx int) {
	if app == nil {
		return
	}
	app.focusedMsgIdx = idx
	sig := ensureInt(&app.focusedMsgIdxSig)
	if sig.Peek() != idx {
		sig.Set(idx)
	}
}
