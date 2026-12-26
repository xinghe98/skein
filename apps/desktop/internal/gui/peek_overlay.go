package gui

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
)

// IsPeekOverlayOpen reports whether the stacked In-Place Peek approval overlay is open.
func (app *App) IsPeekOverlayOpen() bool {
	if app == nil {
		return false
	}
	return ensureBool(&app.peekOverlayOpen).Peek()
}

// PeekSelectedApprovalID returns the approval ID currently focused inside the Peek overlay.
func (app *App) PeekSelectedApprovalID() string {
	if app == nil || !app.IsPeekOverlayOpen() {
		return ""
	}
	return app.peekSelectedApprovalID
}

// PeekDeferredIDs returns a defensive copy of approval IDs deferred from Peek auto-summon.
func (app *App) PeekDeferredIDs() map[string]bool {
	if app == nil || len(app.peekDeferredIDs) == 0 {
		return nil
	}
	out := make(map[string]bool, len(app.peekDeferredIDs))
	for k, v := range app.peekDeferredIDs {
		out[k] = v
	}
	return out
}

// rebuildLocalPendingApprovals populates app.allPendingApprovals from in-memory
// project threads when running without a live *client.Pool (offline / smoke / headless tests).
func (app *App) rebuildLocalPendingApprovals() {
	if app == nil || app.pool != nil {
		return
	}
	var items []pendingApprovalItem
	for _, pg := range app.projects {
		if pg == nil {
			continue
		}
		for _, th := range pg.Threads {
			if th == nil || th.Archived || th.PendingApproval == nil {
				continue
			}
			req := *th.PendingApproval
			if strings.TrimSpace(req.SessionID) == "" {
				req.SessionID = th.ID
			}
			wsRoot := strings.TrimSpace(th.WorktreePath)
			if wsRoot == "" {
				wsRoot = strings.TrimSpace(pg.RootPath)
			}
			createdAt := req.CreatedAt
			if createdAt.IsZero() {
				createdAt = app.effectiveThreadWaitingSince(th)
			}
			items = append(items, pendingApprovalItem{
				Request:       req,
				SessionID:     th.ID,
				SessionTitle:  strings.TrimSpace(th.Title),
				ProjectID:     pg.ID,
				ProjectName:   strings.TrimSpace(pg.Name),
				HostID:        th.HostID,
				WorkspaceRoot: wsRoot,
				Boundary:      protocol.ClassifyApprovalBoundary(req, wsRoot),
				CreatedAt:     createdAt,
			})
		}
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].CreatedAt.Equal(items[j].CreatedAt) {
			return items[i].Request.ApprovalID < items[j].Request.ApprovalID
		}
		if items[i].CreatedAt.IsZero() {
			return false
		}
		if items[j].CreatedAt.IsZero() {
			return true
		}
		return items[i].CreatedAt.Before(items[j].CreatedAt)
	})
	app.setAllPendingApprovals(items)
}

func (app *App) setAllPendingApprovals(items []pendingApprovalItem) {
	if app == nil {
		return
	}
	app.allPendingApprovals = items

	activeIDs := make(map[string]bool, len(items))
	for _, it := range items {
		if it.Request.ApprovalID != "" {
			activeIDs[it.Request.ApprovalID] = true
		}
	}
	for id := range app.peekDeferredIDs {
		if !activeIDs[id] {
			delete(app.peekDeferredIDs, id)
		}
	}
	for id := range app.peekDetailsExpanded {
		if !activeIDs[id] {
			delete(app.peekDetailsExpanded, id)
		}
	}
	if len(app.questionDrafts) > 0 {
		for id := range app.questionDrafts {
			if activeIDs[id] {
				continue
			}
			stillOnThread := false
			for _, pg := range app.projects {
				if pg == nil {
					continue
				}
				for _, th := range pg.Threads {
					if th != nil && th.PendingApproval != nil && questionDraftKey(th.PendingApproval) == id {
						stillOnThread = true
						break
					}
				}
				if stillOnThread {
					break
				}
			}
			if !stillOnThread {
				delete(app.questionDrafts, id)
			}
		}
	}
	app.reconcilePeekOverlayAfterQueueChange()
}

func (app *App) reconcilePeekOverlayAfterQueueChange() {
	if app == nil || !app.IsPeekOverlayOpen() {
		return
	}
	if len(app.allPendingApprovals) == 0 {
		app.ClosePeekOverlay()
		app.showToastSuccess(app.msgs().ApprovalPeekAllHandled())
		return
	}
	if app.peekSelectedApprovalID != "" {
		for _, it := range app.allPendingApprovals {
			if it.Request.ApprovalID == app.peekSelectedApprovalID {
				return
			}
		}
	}
	nextID := app.pickNextPeekApprovalID("")
	app.peekSelectedApprovalID = nextID
	if item, idx := app.currentPeekItem(); idx >= 0 && isQuestionApproval(&item.Request) {
		app.syncQuestionDraftForApproval(&item.Request)
	}
	app.notifyOverlay()
}

func (app *App) pickNextPeekApprovalID(excludeID string) string {
	if len(app.allPendingApprovals) == 0 {
		return ""
	}
	for _, it := range app.allPendingApprovals {
		if it.Request.ApprovalID != excludeID && !app.peekDeferredIDs[it.Request.ApprovalID] {
			return it.Request.ApprovalID
		}
	}
	for _, it := range app.allPendingApprovals {
		if it.Request.ApprovalID != excludeID {
			return it.Request.ApprovalID
		}
	}
	return app.allPendingApprovals[0].Request.ApprovalID
}

func (app *App) currentPeekItem() (pendingApprovalItem, int) {
	if app == nil || len(app.allPendingApprovals) == 0 {
		return pendingApprovalItem{}, -1
	}
	if app.peekSelectedApprovalID != "" {
		for i, it := range app.allPendingApprovals {
			if it.Request.ApprovalID == app.peekSelectedApprovalID {
				return it, i
			}
		}
	}
	return app.allPendingApprovals[0], 0
}

// OpenPeekOverlay summons the centered stacked approval/question overlay without
// switching app.activeThreadID.
func (app *App) OpenPeekOverlay(approvalID string) {
	if app == nil || app.securityAlert != nil {
		return
	}
	if app.pool == nil {
		app.rebuildLocalPendingApprovals()
	}
	if len(app.allPendingApprovals) == 0 {
		app.showToastInfo(app.msgs().ApprovalPeekAllHandled())
		return
	}
	wasOpen := app.IsPeekOverlayOpen()
	if !wasOpen {
		app.peekPrevCtx = app.vim.Context()
		app.peekPrevMode = app.vim.Mode()
		app.cancelComposerFocusPending()
		app.cancelWhichKeyTimer()
		app.cancelTimeoutTimer()
		app.forceWhichKey = false
		if app.vim != nil {
			app.vim.ClearPending()
		}
		if app.flashRuntime != nil && app.flashActive {
			_, _ = app.flashRuntime.HandleKey("<Esc>")
			app.flashActive = false
		}
		app.closeComposerNonModalPopovers()
		ensureBool(&app.sidebarGroupMenuOpen).Set(false)
		ensureBool(&app.sidebarHostPanelOpen).Set(false)
		app.resetNewThreadProjectPickerForDismiss()
	}

	selectedID := ""
	if approvalID != "" {
		for _, it := range app.allPendingApprovals {
			if it.Request.ApprovalID == approvalID {
				selectedID = approvalID
				break
			}
		}
	}
	if selectedID == "" {
		selectedID = app.pickNextPeekApprovalID("")
	}
	app.peekSelectedApprovalID = selectedID
	ensureBool(&app.peekOverlayOpen).Set(true)
	app.questionInputFocus = false

	if item, idx := app.currentPeekItem(); idx >= 0 && isQuestionApproval(&item.Request) {
		app.syncQuestionDraftForApproval(&item.Request)
	}

	if app.vim != nil {
		app.vim.SetMode(vim.ModeNormal)
		app.vim.SetContext(vim.CtxApproval)
	}
	app.modalRootHandle.Focus()
	app.notifyOverlay()
	app.notifyVim()
}

// ClosePeekOverlay dismisses the Peek overlay and restores focus cleanly to the
// previous context without mutating app.activeThreadID.
func (app *App) ClosePeekOverlay() {
	if app == nil || !app.IsPeekOverlayOpen() {
		return
	}
	ensureBool(&app.peekOverlayOpen).Set(false)
	app.peekSelectedApprovalID = ""
	app.questionInputFocus = false

	prevCtx := app.peekPrevCtx
	prevMode := app.peekPrevMode
	app.peekPrevCtx = ""
	app.peekPrevMode = ""

	if !app.vimEnabled {
		if !app.focusStandardComposerIfReady() {
			app.returnToNormalFocus(vim.CtxTimeline)
		}
	} else {
		switch prevCtx {
		case vim.CtxComposer:
			if prevMode == vim.ModeInsert {
				app.enterComposerInsert("i")
			} else {
				app.focusComposerNormal()
			}
		case vim.CtxSidebar, vim.CtxDiff, vim.CtxTimeline, vim.CtxChat:
			app.returnToNormalFocus(prevCtx)
		case vim.CtxPTY:
			if app.terminalOpen {
				app.toggleTerminal(true)
			} else {
				app.returnToNormalFocus(vim.CtxTimeline)
			}
		default:
			app.returnToNormalFocus(vim.CtxTimeline)
		}
	}

	app.notifyOverlay()
	app.notifyVim()
}

// TogglePeekOverlay toggles the In-Place Peek approval overlay.
func (app *App) TogglePeekOverlay() {
	if app == nil {
		return
	}
	if app.IsPeekOverlayOpen() {
		app.ClosePeekOverlay()
		return
	}
	app.OpenPeekOverlay("")
}

// StepPeekApproval moves the active Peek selection forward or backward across
// the approval stack (wrapping cleanly).
func (app *App) StepPeekApproval(delta int) {
	if app == nil || len(app.allPendingApprovals) == 0 {
		return
	}
	if !app.IsPeekOverlayOpen() {
		app.OpenPeekOverlay("")
		return
	}
	n := len(app.allPendingApprovals)
	if n <= 1 {
		return
	}
	_, curIdx := app.currentPeekItem()
	if curIdx < 0 {
		curIdx = 0
	}
	nextIdx := (curIdx + delta) % n
	if nextIdx < 0 {
		nextIdx += n
	}
	nextItem := app.allPendingApprovals[nextIdx]
	app.peekSelectedApprovalID = nextItem.Request.ApprovalID
	app.questionInputFocus = false
	if isQuestionApproval(&nextItem.Request) {
		app.syncQuestionDraftForApproval(&nextItem.Request)
	}
	if app.vim != nil {
		app.vim.SetMode(vim.ModeNormal)
		app.vim.SetContext(vim.CtxApproval)
	}
	app.modalRootHandle.Focus()
	app.notifyOverlay()
	app.notifyVim()
}

// DeferPeekApproval marks the current approval as deferred (suppressing future
// auto-summon while keeping it in Needs You) and advances to the next
// non-deferred approval or closes Peek when none remain.
func (app *App) DeferPeekApproval() {
	if app == nil || !app.IsPeekOverlayOpen() {
		return
	}
	item, idx := app.currentPeekItem()
	if idx < 0 {
		app.ClosePeekOverlay()
		return
	}
	curID := item.Request.ApprovalID
	if app.peekDeferredIDs == nil {
		app.peekDeferredIDs = make(map[string]bool)
	}
	if curID != "" {
		app.peekDeferredIDs[curID] = true
	}

	n := len(app.allPendingApprovals)
	for step := 1; step < n; step++ {
		cand := app.allPendingApprovals[(idx+step)%n]
		if cand.Request.ApprovalID != "" && !app.peekDeferredIDs[cand.Request.ApprovalID] {
			app.peekSelectedApprovalID = cand.Request.ApprovalID
			app.questionInputFocus = false
			if isQuestionApproval(&cand.Request) {
				app.syncQuestionDraftForApproval(&cand.Request)
			}
			app.notifyOverlay()
			return
		}
	}
	app.ClosePeekOverlay()
}

// JumpToPeekSession closes the Peek overlay and switches the main workspace to
// the target approval's session.
func (app *App) JumpToPeekSession() {
	if app == nil || !app.IsPeekOverlayOpen() {
		return
	}
	item, idx := app.currentPeekItem()
	app.ClosePeekOverlay()
	if idx < 0 || item.SessionID == "" {
		return
	}
	if !app.JumpToThread(item.HostID, item.SessionID) {
		if th := app.threadByID(item.SessionID); th != nil {
			app.selectActiveThread(th)
		}
	}
}

func (app *App) isHostSyncingFor(hostID string) bool {
	if app == nil || app.pool == nil {
		return false
	}
	hid := app.resolvePoolHostID(hostID)
	if hid == "" {
		return app.isActiveHostSyncing()
	}
	return app.pool.IsSyncing(hid)
}

func (app *App) findPendingApprovalRequest(sessionID, approvalID string) *protocol.ApprovalRequest {
	for i := range app.allPendingApprovals {
		it := app.allPendingApprovals[i]
		if approvalID != "" && it.Request.ApprovalID == approvalID {
			cp := it.Request
			return &cp
		}
	}
	if th := app.threadByID(sessionID); th != nil && th.PendingApproval != nil {
		if approvalID == "" || th.PendingApproval.ApprovalID == approvalID {
			cp := *th.PendingApproval
			return &cp
		}
	}
	return nil
}

// resolveApprovalForSession resolves a pending risk approval for any session
// (active or background) without mutating app.activeThreadID.
func (app *App) resolveApprovalForSession(sessionID, hostID, approvalID string, decision protocol.ApprovalDecision, note string) {
	if app == nil {
		return
	}
	if app.isHostSyncingFor(hostID) {
		app.showToastWarning(app.msgs().TooltipSyncingBlocked())
		return
	}
	if app.approvalInFlight {
		return
	}
	req := app.findPendingApprovalRequest(sessionID, approvalID)
	if req == nil || isQuestionApproval(req) {
		return
	}
	targetSessionID := strings.TrimSpace(sessionID)
	if targetSessionID == "" {
		targetSessionID = req.SessionID
	}
	targetHostID := strings.TrimSpace(hostID)
	th := app.findThread(targetHostID, targetSessionID)
	if targetHostID == "" && th != nil {
		targetHostID = th.HostID
	}

	if app.pool != nil {
		if !app.hasLivePoolHost(targetHostID) {
			app.showToastError(app.msgs().RemoteHostDisconnectedErr())
			return
		}
		resolvedHost := app.resolvePoolHostID(targetHostID)
		app.approvalInFlight = true
		app.notifyTimeline()
		app.notifyOverlay()
		reqCopy := *req
		app.bgWG.Add(1)
		go func() {
			defer app.bgWG.Done()
			ctx, cancel := context.WithTimeout(app.bgCtx, 5*time.Second)
			defer cancel()
			err := app.pool.RespondApproval(ctx, resolvedHost, protocol.RespondApprovalParams{
				ApprovalID: reqCopy.ApprovalID,
				SessionID:  targetSessionID,
				Decision:   decision,
				Note:       note,
			})
			app.poolMu.Lock()
			app.pendingApprovalDone = true
			app.poolMu.Unlock()
			if err != nil {
				app.enqueueActionError(err)
			}
			app.poolDirty.Store(true)
			app.invalidateUI()
		}()
		return
	}

	// Local/offline headless mode: clear matching approval on target session
	// without switching app.activeThreadID.
	if th != nil && th.PendingApproval != nil && (approvalID == "" || th.PendingApproval.ApprovalID == approvalID) {
		cmd := req.Command
		th.PendingApproval = nil
		th.Status = protocol.SessionIdle
		app.nextMsgID++
		th.Messages = append(th.Messages, &timelineMessage{
			ID:      app.nextMsgID,
			Role:    protocol.RoleAssistant,
			Content: app.msgs().ApprovalResolvedMessage(string(decision), cmd),
			Done:    true,
		})
		app.drainNextQueuedTurn(th)
	}
	delete(app.peekDeferredIDs, req.ApprovalID)
	delete(app.peekDetailsExpanded, req.ApprovalID)
	delete(app.approvalEscalationTier, req.ApprovalID)
	delete(app.approvalNudged, req.ApprovalID)
	app.rebuildLocalPendingApprovals()
	app.rebuildFlatThreads()
	if !app.IsPeekOverlayOpen() && app.vim.Context() == vim.CtxApproval {
		app.returnToNormalFocus(vim.CtxTimeline)
	}
	app.notifySidebar()
	app.notifyTimelineList()
	app.notifyTimeline()
	app.notifyComposer()
	app.notifyOverlay()
}

func (app *App) handlePeekOverlayInput(now time.Time, ev ui.InputEvent) bool {
	if !app.IsPeekOverlayOpen() {
		return false
	}

	// When a text input inside a structured question inside Peek has focus, let
	// typing flow naturally to that input and only intercept Esc to blur back to Peek.
	if app.questionInputFocus {
		if ev.Kind == ui.InputKeyDown && ev.Key == ui.KeyEscape && ev.Mods == 0 {
			app.questionInputFocus = false
			if app.vim != nil {
				app.vim.SetMode(vim.ModeNormal)
				app.vim.SetContext(vim.CtxApproval)
			}
			app.modalRootHandle.Focus()
			app.notifyOverlay()
			app.notifyVim()
			return true
		}
		return false
	}

	switch ev.Kind {
	case ui.InputKeyDown:
		if ev.Key == ui.KeyEscape && ev.Mods == 0 {
			app.DeferPeekApproval()
			return true
		}
		if ev.Key == ui.KeyTab {
			if ev.Mods&ui.Shift != 0 {
				app.StepPeekApproval(-1)
			} else if ev.Mods == 0 {
				app.StepPeekApproval(1)
			}
			return true
		}
		if ev.Key == ui.KeyEnter && ev.Mods == 0 {
			app.JumpToPeekSession()
			return true
		}
		if app.vimEnabled && app.vim != nil {
			if evKey, ok := app.buildVimKeyEventFromKeyDown(now, ev); ok {
				if _, handled := app.vim.DispatchEvent(now, evKey); handled {
					app.surfaceVimLastError()
					app.notifyVim()
					app.notifyOverlay()
					return true
				}
			}
		}
		return true

	case ui.InputText:
		if ev.Text == "" {
			return true
		}
		if app.vimEnabled && app.vim != nil {
			phys, shift := app.consumeRecentPhysicalScan(now, ev)
			for i, r := range ev.Text {
				logical := string(r)
				if r == ' ' {
					logical = "Space"
				}
				var ok bool
				if i == 0 && phys != "" {
					_, ok = app.vim.DispatchEvent(now, vim.KeyEvent{
						LogicalKey:  logical,
						PhysicalKey: phys,
						Shift:       shift,
					})
				} else {
					ch := vim.KeyChord(r)
					if r == ' ' {
						ch = "<Space>"
					}
					_, ok = app.vim.Dispatch(now, ch)
				}
				if ok {
					app.surfaceVimLastError()
				}
			}
			app.notifyVim()
			app.notifyOverlay()
			return true
		}
		// Standard mode quick keys inside Peek (when not typing in a question field).
		switch ev.Text {
		case "x":
			app.DeferPeekApproval()
		}
		return true
	}
	return false
}

func (app *App) renderPeekOverlay(_ ThemeSpec) {
	open := ensureBool(&app.peekOverlayOpen)
	ui.Show(func() bool {
		app.overlayRev.Get()
		return open.Get() && len(app.allPendingApprovals) > 0
	}, func() {
		ui.Overlay(func() {
			backdrop := ui.Box().Key("peek-overlay-backdrop").
				Style(
					style.Position(style.Absolute),
					style.Left(0),
					style.Top(0),
					style.Right(0),
					style.Bottom(0),
					style.Align(style.Center),
					style.Justify(style.Center),
					style.Padding(Space5),
					transitionModalBackdrop().attr(),
					style.Background(func() style.Color {
						app.themeRev.Get()
						return app.surfaceTokens().BackdropScrim
					}),
				).Modal()
			backdrop.OnClick(func() {
				app.DeferPeekApproval()
			})

			backdrop.Children(func() {
				panel := ui.Column().Key("peek-overlay-panel").
					Role(ui.RoleDialog).
					Label(func() string {
						app.shellRev.Get()
						return app.msgs().ApprovalPeekTitle()
					}).
					Style(
						style.Width(640),
						style.MaxWidth(style.Percent(92)),
						style.MaxHeight(style.Percent(86)),
						style.Padding(Space4),
						style.Gap(Space3),
						style.BorderWidth(1),
						style.Radius(RadiusCard),
						style.Dynamic(func() style.Attr {
							app.themeRev.Get()
							tok := app.surfaceTokens()
							return style.Of(
								style.Background(tok.PopoverBg),
								style.BorderColor(tok.HairlineBorder),
								style.Shadow(style.BoxShadow{X: 0, Y: 14, Blur: 36, Spread: 0, Color: tok.ModalShadow}),
							)
						}),
					)
				// Stop backdrop click-to-defer from firing when interacting inside the card.
				panel.OnClick(func() {})

				animateModalPanelEnter(panel).Children(func() {
					type peekPanelKey struct {
						valid          bool
						approvalID     string
						idx            int
						total          int
						sessionID      string
						sessionTitle   string
						projectName    string
						isOtherSession bool
						detailsOpen    bool
						isQuestion     bool
						vimEnabled     bool
						locale         string
						themeRev       uint64
					}
					ui.DynamicOn(func() peekPanelKey {
						app.overlayRev.Get()
						app.sidebarRev.Get()
						app.shellRev.Get()
						tRev := app.themeRev.Get()
						app.vimRev.Get()

						item, idx := app.currentPeekItem()
						if idx < 0 {
							return peekPanelKey{themeRev: tRev}
						}
						req := item.Request
						return peekPanelKey{
							valid:          true,
							approvalID:     req.ApprovalID,
							idx:            idx,
							total:          len(app.allPendingApprovals),
							sessionID:      item.SessionID,
							sessionTitle:   strings.TrimSpace(item.SessionTitle),
							projectName:    strings.TrimSpace(item.ProjectName),
							isOtherSession: item.SessionID != "" && item.SessionID != app.activeThreadID,
							detailsOpen:    app.peekDetailsExpanded != nil && app.peekDetailsExpanded[req.ApprovalID],
							isQuestion:     isQuestionApproval(&req),
							vimEnabled:     app.vimEnabled,
							locale:         app.effectiveLocale(),
							themeRev:       tRev,
						}
					}, func(pk peekPanelKey) {
						if !pk.valid {
							return
						}
						item, idx := app.currentPeekItem()
						if idx < 0 {
							return
						}
						total := len(app.allPendingApprovals)
						spec := app.currentTheme()
						tok := app.surfaceTokens()
						m := app.msgs()
						isOtherSession := pk.isOtherSession

						peekWaitStart := item.CreatedAt
						peekSessionID := item.SessionID
						readPeekElapsed := func() (string, client.EscalationTier) {
							app.sidebarAgeTickRev.Get()
							app.overlayRev.Get()
							ws := peekWaitStart
							if ws.IsZero() {
								if th := app.threadByID(peekSessionID); th != nil {
									ws = app.effectiveThreadWaitingSince(th)
								}
							}
							now := app.now()
							txt := app.formatSidebarElapsed(ws, now)
							tier := client.EscalationNone
							if !ws.IsZero() && app.escalationEnabledFlag() {
								tier = client.EvaluateEscalationTier(now.Sub(ws))
							}
							return txt, tier
						}

						// 1. Header row: Title + Counter (1 / N) + Prev/Next + Defer
						ui.Row().Key("peek-overlay-header").
							Style(style.Width(style.Fill), style.NoShrink(true), style.Align(style.Center), style.Gap(Space2), style.Wrap(true)).
							Children(func() {
								ui.Text(m.ApprovalPeekTitle()).
									Style(
										style.FontSize(14),
										style.FontWeight(style.Bold),
										style.SingleLine(true),
										style.TextColor(spec.UI.Text),
									)
								ui.Text(m.ApprovalPeekCounter(idx+1, total)).
									Key("peek-stack-counter").
									Style(
										style.FontSize(11),
										style.FontWeight(style.Medium),
										style.FontFeatures("tnum"),
										style.SingleLine(true),
										style.Padding(SpaceHair, SpaceTight),
										style.Radius(RadiusSM),
										style.Background(tok.TrayBg),
										style.BorderWidth(1),
										style.BorderColor(tok.HairlineBorder),
										style.TextColor(spec.UI.TextMuted),
									)
								ui.Spacer()
								if total > 1 {
									ui.Button(m.ApprovalPeekPrev()).
										Key("btn-peek-prev").
										KeepFocus().
										Style(style.Padding(Space1, Space2), style.Radius(RadiusMD)).
										OnClick(func() {
											app.StepPeekApproval(-1)
										})
									ui.Button(m.ApprovalPeekNext()).
										Key("btn-peek-next").
										KeepFocus().
										Style(style.Padding(Space1, Space2), style.Radius(RadiusMD)).
										OnClick(func() {
											app.StepPeekApproval(1)
										})
								}
								ui.Button(m.ApprovalPeekDefer()).
									Key("btn-peek-defer").
									KeepFocus().
									Style(style.Padding(Space1, Space2), style.Radius(RadiusMD)).
									OnClick(func() {
										app.DeferPeekApproval()
									})
							})

						// 2. Context bar: Project / Session chip + Other-session cue + Waiting elapsed + Open session
						ui.Row().Key("peek-session-bar").
							Style(
								style.Width(style.Fill),
								style.NoShrink(true),
								style.Padding(SpaceTight, Space2),
								style.Gap(Space2),
								style.Align(style.Center),
								style.Radius(RadiusMD),
								style.Background(tok.TrayBg),
								style.BorderWidth(1),
								style.BorderColor(tok.HairlineBorder),
								style.Wrap(true),
							).
							Children(func() {
								sessionLabel := strings.TrimSpace(item.SessionTitle)
								if sessionLabel == "" {
									sessionLabel = item.SessionID
								}
								if proj := strings.TrimSpace(item.ProjectName); proj != "" {
									ui.Text(proj).
										Key("peek-project-chip").
										Style(
											style.FontSize(11),
											style.FontWeight(style.Semibold),
											style.SingleLine(true),
											style.Padding(SpaceHair, SpaceTight),
											style.Radius(RadiusSM),
											style.Background(tok.CardBg),
											style.BorderWidth(1),
											style.BorderColor(tok.HairlineBorder),
											style.TextColor(spec.UI.Text),
										)
								}
								ui.Text(sessionLabel).
									Key("peek-session-title").
									Style(
										style.FontSize(12),
										style.FontWeight(style.Medium),
										style.SingleLine(true),
										style.MinWidth(0),
										style.Grow(1),
										style.TextColor(spec.UI.Text),
									).
									TruncateMiddle()

								if isOtherSession {
									ui.Text(m.ApprovalPeekOtherSession()).
										Key("peek-other-session-badge").
										Style(
											style.FontSize(10),
											style.SingleLine(true),
											style.Padding(SpaceHair, SpaceTight),
											style.Radius(RadiusSM),
											style.Background(tok.CardBg),
											style.BorderWidth(1),
											style.BorderColor(tok.HairlineBorder),
											style.TextColor(spec.UI.TextMuted),
										)
								}

								// Leaf-only 1Hz elapsed waiting clock so ticking never tears down Peek.
								ui.Show(func() bool {
									txt, _ := readPeekElapsed()
									return txt != ""
								}, func() {
									ui.Text(func() string {
										app.themeRev.Get()
										txt, _ := readPeekElapsed()
										if txt == "" {
											return ""
										}
										return app.msgs().ApprovalWaitingElapsed(txt)
									}).
										Key("peek-waiting-elapsed").
										Style(
											style.FontSize(11),
											style.FontFeatures("tnum"),
											style.SingleLine(true),
											style.NoShrink(true),
											style.TextColor(func() style.Color {
												app.themeRev.Get()
												_, tier := readPeekElapsed()
												if tier >= client.EscalationRing {
													return app.surfaceTokens().StatusApproval
												}
												return app.currentTheme().UI.TextMuted
											}),
										)
								})

								ui.Button(m.ApprovalPeekOpenSession()).
									Key("btn-peek-open-session").
									KeepFocus().
									Style(style.Padding(SpaceHair, Space2), style.Radius(RadiusMD)).
									OnClick(func() {
										app.JumpToPeekSession()
									})
							})

						// 3. Body: Structured Question OR Risk Approval card
						if pk.isQuestion {
							app.renderStructuredQuestionCardForTarget(
								spec,
								func() (*threadItem, *protocol.ApprovalRequest, string, string) {
									cur, curIdx := app.currentPeekItem()
									if curIdx < 0 || !isQuestionApproval(&cur.Request) {
										return nil, nil, "", ""
									}
									reqCopy := cur.Request
									return app.findThread(cur.HostID, cur.SessionID), &reqCopy, cur.SessionID, cur.HostID
								},
								"peek-",
								608,
							)
							return
						}

						app.renderPeekRiskApprovalBody(spec, item)
					})
				})
			})
		})
	})
}

func (app *App) renderPeekRiskApprovalBody(spec ThemeSpec, item pendingApprovalItem) {
	c := ui.Current()
	tok := app.surfaceTokens()
	m := app.msgs()
	req := item.Request
	boundaryLabel, boundaryCol := app.approvalBoundaryBadge(spec, item.Boundary)

	syncingFn := func() bool {
		app.shellRev.Get()
		app.sidebarRev.Get()
		app.overlayRev.Get()
		return app.isHostSyncingFor(item.HostID)
	}
	disabledFn := func() bool {
		app.overlayRev.Get()
		return syncingFn() || app.approvalInFlight
	}
	syncTooltipFn := func() string {
		if syncingFn() {
			return app.msgs().TooltipSyncingBlocked()
		}
		return ""
	}

	summary := approvalRequestSummary(&req)
	hasDetails := strings.TrimSpace(req.Patch) != "" ||
		strings.TrimSpace(req.Cwd) != "" ||
		len(req.FilePaths) > 0 ||
		(strings.TrimSpace(req.Message) != "" && strings.TrimSpace(req.Message) != summary)
	detailsOpen := app.peekDetailsExpanded != nil && app.peekDetailsExpanded[req.ApprovalID]

	ui.Column().Key("peek-approval-body").
		Style(
			style.Width(style.Fill),
			style.MinHeight(0),
			style.Padding(Space3),
			style.Gap(Space2),
			style.Radius(RadiusLG),
			style.Background(tok.CardBg),
			style.BorderWidth(1),
			style.BorderColor(boundaryCol.Alpha(0.55)),
		).
		Children(func() {
			// Fixed top: Boundary chip + summary line
			ui.Row().Style(style.Width(style.Fill), style.NoShrink(true), style.Gap(Space2), style.Align(style.Center), style.Wrap(true)).Children(func() {
				ui.Text(boundaryLabel).
					Key("peek-boundary-badge").
					Style(
						style.FontSize(10),
						style.FontWeight(style.Bold),
						style.SingleLine(true),
						style.Padding(SpaceHair, SpaceTight),
						style.Radius(RadiusSM),
						style.TextColor(boundaryCol),
						style.Background(tok.TrayBg),
						style.BorderWidth(1),
						style.BorderColor(boundaryCol.Alpha(0.55)),
					)
				ui.Text(m.ApprovalBannerTitle(summary)).
					Key("peek-approval-summary").
					Style(
						style.FontSize(13),
						style.FontWeight(style.Semibold),
						style.SingleLine(true),
						style.MinWidth(0),
						style.Grow(1),
						style.TextColor(spec.UI.Text),
					).
					TruncateMiddle().
					Tooltip(summary)
			})

			// Scrollable middle: command, filepath, message, and expandable details
			// bounded dynamically to viewport height so bottom actions never clip.
			ui.ScrollView().Key("peek-approval-content-scroll").
				Style(
					style.Width(style.Fill),
					style.MinHeight(0),
					style.MaxHeight(func() style.Length {
						winH := c.Size().Get().Height
						capH := float32(360)
						if winH > 0 {
							avail := winH*0.86 - 260
							if avail < 120 {
								avail = 120
							}
							if avail < capH {
								capH = avail
							}
						}
						return style.Px(capH)
					}),
				).
				Children(func() {
					ui.Column().Style(style.Width(style.Fill), style.Gap(Space2)).Children(func() {
						if cmd := strings.TrimSpace(req.Command); cmd != "" {
							ui.Box().
								Style(
									style.Width(style.Fill),
									style.Padding(SpaceTight, Space2),
									style.Radius(RadiusMD),
									style.Background(tok.TrayBg),
									style.BorderWidth(1),
									style.BorderColor(tok.HairlineBorder),
								).
								Children(func() {
									ui.Text(cmd).
										Key("peek-approval-command").
										Style(
											style.Font(platformCodeFont()),
											style.FontSize(12),
											style.TextColor(spec.UI.Text),
										).
										Selectable()
								})
						} else if fp := strings.TrimSpace(req.FilePath); fp != "" {
							ui.Text(fp).
								Key("peek-approval-filepath").
								Style(style.FontSize(12), style.TextColor(spec.UI.TextMuted)).
								Selectable()
						}

						if msg := strings.TrimSpace(req.Message); msg != "" && msg != summary {
							ui.Text(msg).
								Key("peek-approval-message").
								Style(style.FontSize(12), style.TextColor(spec.UI.TextMuted)).
								Selectable()
						}

						if hasDetails {
							toggleLabel := m.ApprovalDetailsShow()
							if detailsOpen {
								toggleLabel = m.ApprovalDetailsHide()
							}
							ui.Row().Style(style.Width(style.Fill), style.Align(style.Center)).Children(func() {
								ui.Button(toggleLabel).
									Key("btn-peek-details-toggle").
									KeepFocus().
									Style(style.Padding(SpaceHair, Space2), style.Radius(RadiusSM)).
									OnClick(func() {
										if app.peekDetailsExpanded == nil {
											app.peekDetailsExpanded = make(map[string]bool)
										}
										app.peekDetailsExpanded[req.ApprovalID] = !app.peekDetailsExpanded[req.ApprovalID]
										app.notifyOverlay()
									})
							})

							if detailsOpen {
								ui.ScrollView().Key("peek-details-scroll").
									Style(
										style.Width(style.Fill),
										style.MaxHeight(200),
										style.Padding(Space2),
										style.Radius(RadiusMD),
										style.Background(tok.TrayBg),
										style.BorderWidth(1),
										style.BorderColor(tok.HairlineBorder),
									).
									Children(func() {
										ui.Column().Style(style.Width(style.Fill), style.Gap(Space1)).Children(func() {
											if cwd := strings.TrimSpace(req.Cwd); cwd != "" {
												ui.Text(cwd).Style(style.FontSize(11), style.TextColor(spec.UI.TextMuted)).Selectable()
											}
											if len(req.FilePaths) > 0 {
												ui.Text(strings.Join(req.FilePaths, "\n")).
													Style(style.FontSize(11), style.TextColor(spec.UI.TextMuted)).
													Selectable()
											}
											if patch := strings.TrimSpace(req.Patch); patch != "" {
												ui.Text(patch).
													Key("peek-approval-patch").
													Style(style.Font(platformCodeFont()), style.FontSize(11), style.TextColor(spec.UI.Text)).
													Selectable()
											}
										})
									})
							}
						}
					})
				})

			// Fixed bottom: syncing warning + action buttons
			ui.Show(syncingFn, func() {
				ui.Text(m.ApprovalSyncingLocked()).
					Role(ui.RoleStatus).
					Style(style.FontSize(11), style.FontWeight(style.Bold), style.NoShrink(true), style.TextColor(tok.StatusApproval))
			})

			// Action bar targeting this item's session without switching activeThreadID
			ui.Row().Style(style.Width(style.Fill), style.NoShrink(true), style.Gap(SpaceTight), style.Wrap(true), style.Justify(style.End), style.Align(style.Center)).Children(func() {
				onceLabel := m.ApprovalApproveOnce()
				sessLabel := m.ApprovalApproveSession()
				denyLabel := m.ApprovalDeny()
				if !app.vimEnabled {
					onceLabel = m.ApprovalApproveOnceStandard()
					sessLabel = m.ApprovalApproveSessionStandard()
					denyLabel = m.ApprovalDenyStandard()
				}

				ui.PrimaryButton(onceLabel).
					Key("btn-peek-approve-once").
					KeepFocus().
					Disabled(disabledFn).
					Tooltip(syncTooltipFn).
					Style(style.Padding(Space1, SpaceSnug)).
					OnClick(func() {
						app.resolveApprovalForSession(item.SessionID, item.HostID, req.ApprovalID, protocol.DecisionApproveOnce, "")
					})

				ui.Button(sessLabel).
					Key("btn-peek-approve-session").
					KeepFocus().
					Disabled(disabledFn).
					Tooltip(syncTooltipFn).
					Style(style.Padding(Space1, SpaceSnug)).
					OnClick(func() {
						app.resolveApprovalForSession(item.SessionID, item.HostID, req.ApprovalID, protocol.DecisionApproveSession, "")
					})

				ui.Button(denyLabel).
					Key("btn-peek-approve-deny").
					KeepFocus().
					Disabled(disabledFn).
					Tooltip(syncTooltipFn).
					Style(style.Padding(Space1, SpaceSnug)).
					OnClick(func() {
						app.resolveApprovalForSession(item.SessionID, item.HostID, req.ApprovalID, protocol.DecisionDeny, "")
					})
			})
		})
}
