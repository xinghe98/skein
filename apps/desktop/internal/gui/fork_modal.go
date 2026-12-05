package gui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	forkDestSame             = "same"
	forkDestNewWorktree      = "new_worktree"
	forkDestExistingWorktree = "existing_worktree"

	forkStrategyNative  = "fork"
	forkStrategyHandoff = "handoff"
)

type forkRequest struct {
	SourceSessionID string
	WorktreeID      string
	CreateWorktree  bool
	WorktreeBranch  string
	Title           string
	TargetHarness   protocol.HarnessKind
}

func buildHandoffDraft(
	th *threadItem,
	goal string,
	diffFiles []protocol.DiffFileStat,
	planSteps []protocol.PlanStep,
) string {
	var b strings.Builder
	trimmedGoal := strings.TrimSpace(goal)
	if trimmedGoal != "" {
		b.WriteString("## Goal\n")
		b.WriteString(trimmedGoal)
		b.WriteString("\n\n")
	}

	if th != nil {
		b.WriteString("## Source Context\n")
		fmt.Fprintf(&b, "- Thread: %s\n", th.Title)
		if th.ProjectName != "" {
			fmt.Fprintf(&b, "- Project: %s\n", th.ProjectName)
		}
		if branch := th.SourceBranch(); branch != "" {
			fmt.Fprintf(&b, "- Branch: %s\n", branch)
		}
		if th.WorktreePath != "" {
			fmt.Fprintf(&b, "- Worktree: %s\n", th.WorktreePath)
		}
		b.WriteString("\n")
	}

	if ordered := OrderDiffFiles(diffFiles, DiffOrderSmart); len(ordered) > 0 {
		b.WriteString("## Touched Files\n")
		limit := min(len(ordered), 8)
		for _, item := range ordered[:limit] {
			fmt.Fprintf(&b, "- `%s` (+%d -%d)\n", item.Stat.Path, item.Stat.Additions, item.Stat.Deletions)
		}
		if len(ordered) > limit {
			fmt.Fprintf(&b, "- (+%d more files)\n", len(ordered)-limit)
		}
		b.WriteString("\n")
	}

	var remaining []protocol.PlanStep
	for _, st := range planSteps {
		if st.Status != "done" && st.Status != "skipped" {
			remaining = append(remaining, st)
		}
	}
	if len(remaining) > 0 {
		b.WriteString("## Remaining Plan Items\n")
		for _, st := range remaining {
			fmt.Fprintf(&b, "- [%s] %s\n", st.Status, st.Title)
		}
		b.WriteString("\n")
	}

	if th != nil {
		for i := len(th.Messages) - 1; i >= 0; i-- {
			msg := th.Messages[i]
			if msg.Role == protocol.RoleAssistant && strings.TrimSpace(msg.Content) != "" {
				snippet := truncateRunes(strings.TrimSpace(msg.Content), 240)
				if len([]rune(strings.TrimSpace(msg.Content))) > 240 {
					snippet += "…"
				}
				b.WriteString("## Latest Summary\n")
				b.WriteString(snippet)
				b.WriteString("\n")
				break
			}
		}
	}

	return strings.TrimSpace(b.String())
}

func (app *App) forkSourceThread() *threadItem {
	if app.forkSourceSessionID != "" {
		return app.findThreadByID(app.forkSourceSessionID)
	}
	return app.activeThread()
}

func defaultForkDestForThread(th *threadItem, strategy string) string {
	if strategy == forkStrategyHandoff || th == nil {
		return forkDestSame
	}
	// Avoid T3 Code #27065 clobbering: default to New Isolated Worktree when the
	// parent session is already in a non-main worktree or shares its worktree.
	inNonMainWT := !th.IsMainWorktree && (th.WorktreeID != "" || (th.WorktreeName != "" && th.WorktreeName != "main"))
	if inNonMainWT || th.SharedWorktreeCount > 1 {
		return forkDestNewWorktree
	}
	return forkDestSame
}

func (app *App) openForkModal() {
	app.openForkModalWithStrategy(forkStrategyNative)
}

func (app *App) openHandoffModal() {
	app.openForkModalWithStrategy(forkStrategyHandoff)
}

func (app *App) openForkModalWithStrategy(strategy string) {
	if app.securityAlert != nil || app.forkInFlight {
		return
	}
	th := app.activeThread()
	if th == nil {
		return
	}
	canFork := th.Capabilities.CanFork || app.hasAlternativeAvailableHarness(th)
	if strategy == forkStrategyNative && !canFork {
		strategy = forkStrategyHandoff
	}

	app.capturePrevOverlayContext()
	app.dismissAllTransientOverlays(true)
	app.forkStrategy = strategy
	app.forkSourceSessionID = th.ID
	app.forkTitleDraft = app.msgs().ForkDefaultTitle(th.Title)
	app.forkBranchDraft = ""
	app.forkModalErr = ""
	app.forkInFlight = false

	app.handoffGoalDraft = ""
	app.handoffPromptDirty = false
	app.handoffPromptDraft = buildHandoffDraft(th, "", app.diffFiles, app.planSteps)

	if strategy == forkStrategyHandoff {
		app.handoffFocusPending = true
		app.forkTitleFocusPending = false
	} else {
		app.forkTitleFocusPending = true
		app.handoffFocusPending = false
	}

	app.forkDestMode = defaultForkDestForThread(th, strategy)

	app.forkExistingWorktreeID = ""
	wts := app.projectWorktreesForThread(th)
	srcWTKey := canonicalWorktreeKey(th.ProjectID, th.WorktreeID, wts)
	for _, wt := range wts {
		if canonicalWorktreeKey(th.ProjectID, wt.ID, wts) != srcWTKey {
			app.forkExistingWorktreeID = wt.ID
			break
		}
	}

	target := th.Harness
	if strategy == forkStrategyNative && (!th.Capabilities.CanFork || !isStructuredHarness(target)) {
		if hs, ok := app.hostStateForID(th.HostID); ok {
			for _, hi := range hs.Harnesses {
				if hi.Available && isStructuredHarness(hi.Kind) && hi.Kind != th.Harness {
					target = hi.Kind
					break
				}
			}
		}
	}
	if !isStructuredHarness(target) {
		target = protocol.HarnessCodex
	}
	app.forkTargetHarness = target

	app.forkModalOpen = true
	app.vim.SetMode(vim.ModeOverlay)
	app.vim.SetContext(vim.CtxOverlay)
}

func (app *App) switchForkModalStrategy(next string, th *threadItem) {
	if app.forkInFlight || app.forkStrategy == next {
		return
	}
	if next == forkStrategyNative && th != nil {
		canFork := th.Capabilities.CanFork || app.hasAlternativeAvailableHarness(th)
		if !canFork {
			return
		}
		if !th.Capabilities.CanFork && app.forkTargetHarness == th.Harness {
			if hs, ok := app.hostStateForID(th.HostID); ok {
				for _, hi := range hs.Harnesses {
					if hi.Available && isStructuredHarness(hi.Kind) && hi.Kind != th.Harness {
						app.forkTargetHarness = hi.Kind
						break
					}
				}
			}
		}
	}
	app.forkStrategy = next
	app.forkModalErr = ""
	app.forkDestMode = defaultForkDestForThread(th, next)
	if next == forkStrategyHandoff {
		if strings.TrimSpace(app.handoffPromptDraft) == "" && th != nil {
			app.handoffPromptDraft = buildHandoffDraft(th, app.handoffGoalDraft, app.diffFiles, app.planSteps)
		}
		app.handoffFocusPending = true
		app.forkTitleFocusPending = false
	} else {
		app.forkTitleFocusPending = true
		app.handoffFocusPending = false
	}
}

func (app *App) closeForkModal() {
	if !app.forkModalOpen {
		return
	}
	app.forkModalOpen = false
	app.forkModalErr = ""
	app.forkBranchDraft = ""
	app.forkSourceSessionID = ""
	app.forkInFlight = false
	app.returnToNormalFocus(app.restoredOverlayContext())
}

func (app *App) closeHandoffModal() {
	app.closeForkModal()
}

func (app *App) submitForkModal() {
	if app.forkInFlight {
		return
	}
	if app.forkStrategy == forkStrategyHandoff {
		app.submitHandoffModal()
		return
	}
	th := app.forkSourceThread()
	if th == nil {
		app.closeForkModal()
		return
	}
	req := forkRequest{
		SourceSessionID: th.ID,
		Title:           strings.TrimSpace(app.forkTitleDraft),
		TargetHarness:   app.forkTargetHarness,
	}
	switch app.forkDestMode {
	case forkDestNewWorktree:
		req.CreateWorktree = true
		req.WorktreeBranch = strings.TrimSpace(app.forkBranchDraft)
	case forkDestExistingWorktree:
		req.WorktreeID = strings.TrimSpace(app.forkExistingWorktreeID)
		if req.WorktreeID == "" {
			req.WorktreeID = th.WorktreeID
		}
	default:
		req.WorktreeID = th.WorktreeID
	}
	app.executeForkSession(req)
}

func (app *App) submitHandoffModal() {
	if app.forkInFlight {
		return
	}
	th := app.forkSourceThread()
	if th == nil {
		app.closeForkModal()
		return
	}
	goal := strings.TrimSpace(app.handoffGoalDraft)
	prompt := strings.TrimSpace(app.handoffPromptDraft)
	if prompt == "" {
		prompt = buildHandoffDraft(th, goal, app.diffFiles, app.planSteps)
	}
	if prompt == "" {
		return
	}
	title := goal
	if title == "" {
		title = th.Title + " → " + app.msgs().ComposerHandoff()
	}

	targetHarness := app.forkTargetHarness
	if !isStructuredHarness(targetHarness) {
		targetHarness = th.Harness
	}
	baseBranch := app.resolveMergeTargetBranch(th)

	var (
		targetWTID     string
		createWorktree bool
		wtBranch       string
	)
	switch app.forkDestMode {
	case forkDestNewWorktree:
		createWorktree = true
		wtBranch = strings.TrimSpace(app.forkBranchDraft)
	case forkDestExistingWorktree:
		targetWTID = strings.TrimSpace(app.forkExistingWorktreeID)
		if targetWTID == "" {
			targetWTID = th.WorktreeID
		}
	default:
		targetWTID = th.WorktreeID
	}

	if app.pool != nil {
		if !app.hasLivePoolHost(th.HostID) {
			app.forkModalErr = app.msgs().RemoteHostDisconnectedErr()
			return
		}
		hostID := app.resolvePoolHostID(th.HostID)
		projID := th.ProjectID
		m := app.msgs()
		params := protocol.SessionHandoffParams{
			SessionID:      th.ID,
			Goal:           goal,
			SummaryPrompt:  prompt,
			Title:          title,
			WorktreeID:     targetWTID,
			CreateWorktree: createWorktree,
			WorktreeBranch: wtBranch,
			BaseBranch:     baseBranch,
		}
		if createWorktree {
			params.WorktreeID = ""
		}
		if targetHarness != th.Harness {
			params.TargetHarness = targetHarness
		}
		app.forkInFlight = true
		app.forkModalErr = ""
		app.bgWG.Add(1)
		go func() {
			defer app.bgWG.Done()
			ctx, cancel := context.WithTimeout(app.bgCtx, 10*time.Second)
			defer cancel()
			res, err := app.pool.HandoffSession(ctx, hostID, params)
			if err == nil && createWorktree {
				_, _ = app.pool.ListWorktrees(ctx, hostID, projID)
			}
			app.poolMu.Lock()
			app.pendingHandoffDone = true
			if err != nil {
				app.pendingHandoffErr = localizeRPCErrorWith(m, err)
			} else {
				app.pendingHandoffErr = ""
				if res.Session.ID != "" {
					app.pendingActiveThreadID = res.Session.ID
				}
				displayTitle := res.Session.Title
				if strings.TrimSpace(displayTitle) == "" {
					displayTitle = title
				}
				app.pendingToasts = append(app.pendingToasts, pendingToastItem{
					Text:    m.ToastHandoffSucceeded(displayTitle),
					IsError: false,
				})
			}
			app.poolMu.Unlock()
			app.poolDirty.Store(true)
			app.invalidateUI()
		}()
		return
	}

	// Offline / smoke mode: create a linked child thread with opening handoff prompt.
	app.nextMsgID++
	pg := app.projectByID(th.ProjectID)
	wtID := th.WorktreeID
	wtName := th.WorktreeName
	wtPath := th.WorktreePath
	branchName := th.SourceBranch()
	wtBase := th.BaseBranch
	isMainWT := th.IsMainWorktree

	if createWorktree {
		branchName = wtBranch
		if branchName == "" {
			branchName = fmt.Sprintf("skein/%06x", app.nextMsgID)
		}
		wtID = fmt.Sprintf("wt-%d", app.nextMsgID)
		wtName = fmt.Sprintf("wt-%d", app.nextMsgID)
		wtPath = ""
		wtBase = baseBranch
		isMainWT = false
		if pg != nil {
			pg.Worktrees = append(pg.Worktrees, protocol.WorktreeInfo{
				ID:         wtID,
				ProjectID:  pg.ID,
				Name:       wtName,
				Branch:     branchName,
				BaseBranch: baseBranch,
				IsMain:     false,
			})
		}
	} else if targetWTID != "" && pg != nil {
		for _, wt := range pg.Worktrees {
			if wt.ID == targetWTID {
				wtID = wt.ID
				wtName = wt.Name
				wtPath = wt.Path
				branchName = wt.Branch
				wtBase = wt.BaseBranch
				isMainWT = wt.IsMain
				break
			}
		}
	}

	var srcCtx *protocol.SessionSourceContext
	if th.SourceContext != nil && !createWorktree && targetWTID == th.WorktreeID {
		cp := *th.SourceContext
		srcCtx = &cp
	} else {
		srcCtx = &protocol.SessionSourceContext{
			WorktreePath: wtPath,
			Branch:       branchName,
		}
	}

	modelLabel := th.ModelLabel
	if targetHarness != th.Harness {
		hs, ok := app.hostStateForID(th.HostID)
		modelLabel = defaultModelLabelForHarness(targetHarness, hs, ok)
	}

	app.nextMsgID++
	childID := fmt.Sprintf("sess-handoff-%d", app.nextMsgID)
	app.nextMsgID++
	openMsgID := app.nextMsgID
	child := &threadItem{
		ID:              childID,
		ProjectID:       th.ProjectID,
		ProjectName:     th.ProjectName,
		HostID:          th.HostID,
		HostCapsule:     th.HostCapsule,
		ParentSessionID: th.ID,
		WorktreeID:      wtID,
		WorktreeName:    wtName,
		WorktreePath:    wtPath,
		BranchName:      branchName,
		BaseBranch:      wtBase,
		IsMainWorktree:  isMainWT,
		Title:           title,
		Age:             "now",
		Harness:         targetHarness,
		ModelLabel:      modelLabel,
		AccessMode:      th.AccessMode,
		Status:          protocol.SessionIdle,
		Capabilities:    th.Capabilities,
		SourceContext:   srcCtx,
		Messages: []*timelineMessage{
			{
				ID:      openMsgID,
				MsgKey:  fmt.Sprintf("%s-open-%d", childID, openMsgID),
				Role:    protocol.RoleUser,
				Content: prompt,
				Done:    true,
			},
		},
	}
	if pg != nil {
		pg.Threads = append(pg.Threads, child)
		recomputeProjectWorktreeCounts(pg)
	}
	app.forkModalOpen = false
	app.forkModalErr = ""
	app.forkBranchDraft = ""
	app.forkSourceSessionID = ""
	app.forkInFlight = false
	app.awaitingHandoffThreadID = ""
	app.awaitingHandoffUntil = time.Time{}
	app.activeThreadID = child.ID
	app.rebuildFlatThreads()
	app.selectActiveThread(child)
	app.showToast(app.msgs().ToastHandoffSucceeded(child.Title), false)
	app.returnToNormalFocus(vim.CtxChat)
}

func (app *App) executeForkSession(req forkRequest) {
	if app.forkInFlight {
		return
	}
	var th *threadItem
	if req.SourceSessionID != "" {
		th = app.findThreadByID(req.SourceSessionID)
	} else {
		th = app.activeThread()
	}
	if th == nil {
		if app.forkModalOpen {
			app.closeForkModal()
		}
		return
	}
	targetHarness := req.TargetHarness
	if !isStructuredHarness(targetHarness) {
		targetHarness = th.Harness
	}
	m := app.msgs()
	sameHarness := targetHarness == th.Harness
	if sameHarness && !th.Capabilities.CanFork {
		if app.forkModalOpen {
			app.forkModalErr = m.TooltipUnsupportedFork()
		} else {
			app.showToastError(m.TooltipUnsupportedFork())
		}
		return
	}

	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = m.ForkDefaultTitle(th.Title)
	}
	baseBranch := app.resolveMergeTargetBranch(th)

	if app.pool != nil {
		if !app.hasLivePoolHost(th.HostID) {
			errMsg := m.RemoteHostDisconnectedErr()
			if app.forkModalOpen {
				app.forkModalErr = errMsg
			} else {
				app.showToastError(errMsg)
			}
			return
		}
		hostID := app.resolvePoolHostID(th.HostID)
		projID := th.ProjectID
		params := protocol.ForkSessionParams{
			SessionID:      th.ID,
			WorktreeID:     strings.TrimSpace(req.WorktreeID),
			CreateWorktree: req.CreateWorktree,
			WorktreeBranch: strings.TrimSpace(req.WorktreeBranch),
			BaseBranch:     baseBranch,
			Title:          title,
			TargetHarness:  targetHarness,
		}
		if req.CreateWorktree {
			params.WorktreeID = ""
		} else if params.WorktreeID == "" {
			params.WorktreeID = th.WorktreeID
		}

		app.forkModalErr = ""
		app.forkInFlight = true
		app.bgWG.Add(1)
		go func() {
			defer app.bgWG.Done()
			ctx, cancel := context.WithTimeout(app.bgCtx, 10*time.Second)
			defer cancel()
			forked, err := app.pool.ForkSessionWithOptions(ctx, hostID, params)
			if err == nil && req.CreateWorktree {
				_, _ = app.pool.ListWorktrees(ctx, hostID, projID)
			}
			app.poolMu.Lock()
			app.pendingForkDone = true
			if err != nil {
				app.pendingForkErr = localizeRPCErrorWith(m, err)
			} else {
				app.pendingForkSucceeded = true
				app.pendingForkErr = ""
				if forked.ID != "" {
					app.pendingActiveThreadID = forked.ID
				}
				displayTitle := forked.Title
				if strings.TrimSpace(displayTitle) == "" {
					displayTitle = title
				}
				app.pendingToasts = append(app.pendingToasts, pendingToastItem{
					Text:    m.ToastForkSucceeded(displayTitle),
					IsError: false,
				})
			}
			app.poolMu.Unlock()
			app.poolDirty.Store(true)
			app.invalidateUI()
		}()
		return
	}

	// Offline smoke fork
	app.nextMsgID++
	pg := app.projectByID(th.ProjectID)
	wtID := th.WorktreeID
	wtName := th.WorktreeName
	wtPath := th.WorktreePath
	branchName := th.SourceBranch()
	wtBase := th.BaseBranch
	isMainWT := th.IsMainWorktree

	if req.CreateWorktree {
		branchName = strings.TrimSpace(req.WorktreeBranch)
		if branchName == "" {
			branchName = fmt.Sprintf("skein/%06x", app.nextMsgID)
		}
		wtID = fmt.Sprintf("wt-%d", app.nextMsgID)
		wtName = fmt.Sprintf("wt-%d", app.nextMsgID)
		wtPath = ""
		wtBase = baseBranch
		isMainWT = false
		if pg != nil {
			pg.Worktrees = append(pg.Worktrees, protocol.WorktreeInfo{
				ID:         wtID,
				ProjectID:  pg.ID,
				Name:       wtName,
				Branch:     branchName,
				BaseBranch: baseBranch,
				IsMain:     false,
			})
		}
	} else if req.WorktreeID != "" && pg != nil {
		for _, wt := range pg.Worktrees {
			if wt.ID == req.WorktreeID {
				wtID = wt.ID
				wtName = wt.Name
				wtPath = wt.Path
				branchName = wt.Branch
				wtBase = wt.BaseBranch
				isMainWT = wt.IsMain
				break
			}
		}
	}

	var srcCtx *protocol.SessionSourceContext
	if th.SourceContext != nil && !req.CreateWorktree && (req.WorktreeID == "" || req.WorktreeID == th.WorktreeID) {
		cp := *th.SourceContext
		srcCtx = &cp
	} else {
		srcCtx = &protocol.SessionSourceContext{
			WorktreePath: wtPath,
			Branch:       branchName,
		}
	}

	modelLabel := th.ModelLabel
	if targetHarness != th.Harness {
		hs, ok := app.hostStateForID(th.HostID)
		modelLabel = defaultModelLabelForHarness(targetHarness, hs, ok)
	}

	forked := &threadItem{
		ID:              fmt.Sprintf("sess-fork-%d", app.nextMsgID),
		ProjectID:       th.ProjectID,
		ProjectName:     th.ProjectName,
		HostID:          th.HostID,
		HostCapsule:     th.HostCapsule,
		ParentSessionID: th.ID,
		WorktreeID:      wtID,
		WorktreeName:    wtName,
		WorktreePath:    wtPath,
		BranchName:      branchName,
		BaseBranch:      wtBase,
		IsMainWorktree:  isMainWT,
		Title:           title,
		Age:             "now",
		Harness:         targetHarness,
		ModelLabel:      modelLabel,
		AccessMode:      th.AccessMode,
		Status:          protocol.SessionIdle,
		Capabilities:    th.Capabilities,
		SourceContext:   srcCtx,
		Messages:        append([]*timelineMessage(nil), th.Messages...),
	}
	if pg != nil {
		pg.Threads = append(pg.Threads, forked)
		recomputeProjectWorktreeCounts(pg)
	}
	app.forkModalOpen = false
	app.forkModalErr = ""
	app.forkBranchDraft = ""
	app.forkSourceSessionID = ""
	app.activeThreadID = forked.ID
	app.rebuildFlatThreads()
	app.selectActiveThread(forked)
	app.showToast(m.ToastForkSucceeded(forked.Title), false)
	app.returnToNormalFocus(vim.CtxChat)
}

func (app *App) renderForkModal(c *ui.Context, spec ThemeSpec) {
	if !app.forkModalOpen || app.securityAlert != nil {
		return
	}
	th := app.forkSourceThread()
	if th == nil {
		app.closeForkModal()
		return
	}
	t := c.Theme()
	m := app.msgs()
	busy := app.forkInFlight
	isHandoff := app.forkStrategy == forkStrategyHandoff
	canNativeOrPortableFork := th.Capabilities.CanFork || app.hasAlternativeAvailableHarness(th)

	wts := app.projectWorktreesForThread(th)
	srcWTKey := canonicalWorktreeKey(th.ProjectID, th.WorktreeID, wts)
	otherWts := make([]protocol.WorktreeInfo, 0, len(wts))
	existingStillValid := false
	for _, wt := range wts {
		if canonicalWorktreeKey(th.ProjectID, wt.ID, wts) == srcWTKey {
			continue
		}
		otherWts = append(otherWts, wt)
		if wt.ID == app.forkExistingWorktreeID {
			existingStillValid = true
		}
	}
	if app.forkDestMode == forkDestExistingWorktree && !existingStillValid {
		app.forkDestMode = forkDestSame
		app.forkExistingWorktreeID = ""
	}

	_, winH := c.Size()
	compact := winH > 0 && winH < 660
	scrimPad := float32(24)
	panelPad := float32(20)
	panelGap := float32(14)
	promptMinLines, promptMaxLines := 6, 12
	if compact {
		scrimPad = 12
		panelPad = 14
		panelGap = 10
		promptMinLines, promptMaxLines = 4, 7
	}

	scrollMaxH := float32(440)
	if winH > 0 {
		errReserve := float32(0)
		if app.forkModalErr != "" {
			errReserve = 48
		}
		avail := winH*0.88 - 176 - errReserve
		if avail < 120 {
			avail = 120
		}
		if avail < scrollMaxH {
			scrollMaxH = avail
		}
	}

	cardCursor := ui.CursorPointer
	if busy {
		cardCursor = ui.CursorDefault
	}

	isNativeFork := app.forkTargetHarness == th.Harness && th.Capabilities.CanFork
	modalTitle := m.ForkModalTitle()
	modalSubtitle := m.ForkModalSubtitle(th.Title)
	if isHandoff {
		modalTitle = m.HandoffModalTitle()
		modalSubtitle = m.HandoffModalSubtitle()
	}

	// 4-Layer Strict Modal Lock matching project_modal.go:
	// Full-screen scrim swallows clicks without auto-dismissing and does not register
	// HandleInput so modal-internal ui.Scroll receives mouse wheel events cleanly.
	ui.Overlay(c, func() {
		scrim := ui.Box(c.Key("fork-modal-scrim")).
			Absolute().
			Left(0).Top(0).Right(0).Bottom(0).
			Center().
			Modal().
			Background(spec.Tokens.BackdropScrim).
			Padding(scrimPad).
			Transition(transitionModalBackdrop()).
			OnClick(func() {})
		if scrim.OverlayShortcut(0, ui.KeyEscape) && !busy {
			app.closeForkModal()
		}
		scrim.Children(func() {
			panelW := float32(580)
			if isHandoff {
				panelW = 620
			}
			panel := ui.Column(c.Key("fork-modal-panel")).
				Role(ui.RoleDialog).
				Label(modalTitle).
				Width(panelW).
				MaxWidthPercent(92).
				MaxHeightPercent(88).
				Clip().
				Padding(panelPad).
				Gap(panelGap).
				Background(spec.ComposerBg).
				Border(1, spec.Tokens.HairlineBorder).
				Radius(RadiusComposer).
				Shadow(0, 14, 36, 0, spec.Tokens.ModalShadow).
				OnClick(func() {})
			animateModalPanelEnter(c, panel).
				Children(func() {
					// Header with unified [Fork | Handoff] mode tabs + explicit close button (×)
					ui.Row(c.Key("fork-modal-header")).FillWidth().Shrink(0).AlignItems(ui.Start).Gap(10).Children(func() {
						ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
							ui.Text(c, modalTitle).FontSize(16).Bold().TextColor(t.Text)
							ui.Text(c, modalSubtitle).FontSize(12).TextColor(t.TextMuted)
						})

						ui.Row(c.Key("fork-strategy-tabs")).
							Role(ui.RoleTabList).
							Shrink(0).
							Padding(2).
							Gap(2).
							Background(spec.Tokens.TrayBg).
							Border(1, spec.Tokens.HairlineBorder).
							Radius(RadiusMD).
							AlignItems(ui.Center).
							Children(func() {
								forkTab := ui.Button(c.Key("tab-fork-strategy-native"), m.ComposerForkSession()).
									Role(ui.RoleTab).
									Selected(!isHandoff).
									Disabled(busy || !canNativeOrPortableFork).
									KeepFocus().
									Padding(3, 10).
									Radius(NestedRadius(RadiusMD, 2)).
									Transition(transitionInteractiveColors())
								if !canNativeOrPortableFork {
									forkTab.Tooltip(m.TooltipUnsupportedFork())
								}
								if !isHandoff {
									forkTab.Background(spec.Tokens.CardBg).Border(1, t.Accent).TextColor(t.Text)
								} else {
									forkTab.Background(spec.Transparent).Border(0, spec.Transparent).TextColor(t.TextMuted)
								}
								if forkTab.Clicked() && !busy && canNativeOrPortableFork {
									app.switchForkModalStrategy(forkStrategyNative, th)
								}

								handoffTab := ui.Button(c.Key("tab-fork-strategy-handoff"), m.ComposerHandoff()).
									Role(ui.RoleTab).
									Selected(isHandoff).
									Disabled(busy).
									KeepFocus().
									Padding(3, 10).
									Radius(NestedRadius(RadiusMD, 2)).
									Transition(transitionInteractiveColors())
								if isHandoff {
									handoffTab.Background(spec.Tokens.CardBg).Border(1, t.Accent).TextColor(t.Text)
								} else {
									handoffTab.Background(spec.Transparent).Border(0, spec.Transparent).TextColor(t.TextMuted)
								}
								if handoffTab.Clicked() && !busy {
									app.switchForkModalStrategy(forkStrategyHandoff, th)
								}
							})

						closeBtn := ui.Button(c.Key("btn-fork-modal-close"), "✕").
							Role(ui.RoleButton).
							Label(m.CommonClose()).
							Shrink(0).
							MinWidth(32).
							MinHeight(32).
							Disabled(busy).
							Radius(RadiusMD).
							TextColor(t.TextMuted).
							Padding(4, 8).
							Transition(transitionInteractiveColors())
						if !busy && closeBtn.Hovered() {
							closeBtn.Background(t.SurfaceHover).TextColor(t.Text)
						}
						if closeBtn.Clicked() && !busy {
							app.closeForkModal()
						}
					})

					// Scrollable body
					ui.Scroll(c.Key("fork-modal-scroll")).
						FillWidth().
						Grow(1).
						MinHeight(0).
						MaxHeight(scrollMaxH).
						Children(func() {
							ui.Column(c).FillWidth().Gap(12).Children(func() {
								if isHandoff {
									// Handoff Input 1: Next Thread Goal
									ui.Column(c.Key("handoff-goal-section")).FillWidth().Gap(SpaceTight).Children(func() {
										ui.Text(c, m.HandoffGoalLabel()).FontSize(12).Bold().TextColor(t.TextMuted)
										goalInput := ui.TextInput(c.Key("handoff-goal-input"), &app.handoffGoalDraft).
											Bind(&app.handoffGoalHandle).
											Placeholder(m.HandoffGoalPlaceholder()).
											Label(m.HandoffGoalLabel()).
											ReadOnly(busy).
											FillWidth().
											Radius(RadiusMD).
											OnTextKey(func(k ui.TextKey) bool {
												if k.Key == ui.KeyEscape && k.Mods == 0 {
													if !busy {
														app.closeForkModal()
													}
													return true
												}
												if k.Key == ui.KeyEnter && k.Mods&(ui.Cmd|ui.Ctrl) != 0 && k.Mods&(ui.Shift|ui.Alt) == 0 {
													if !busy {
														app.handoffGoalDraft = k.Text()
														if !app.handoffPromptDirty {
															app.handoffPromptDraft = buildHandoffDraft(th, app.handoffGoalDraft, app.diffFiles, app.planSteps)
														}
														if strings.TrimSpace(app.handoffPromptDraft) != "" {
															app.submitHandoffModal()
														}
													}
													return true
												}
												return false
											})
										if app.handoffFocusPending {
											app.handoffFocusPending = false
											app.handoffGoalHandle.Focus(c)
										}
										if goalInput.Changed() && !busy {
											app.forkModalErr = ""
											if !app.handoffPromptDirty {
												app.handoffPromptDraft = buildHandoffDraft(th, app.handoffGoalDraft, app.diffFiles, app.planSteps)
											}
										}
									})

									// Handoff Input 2: Editable Handoff Prompt + Refresh Draft
									promptBoxInset := Space1
									promptBoxRadius := RadiusLG
									promptInnerRadius := NestedRadius(promptBoxRadius, promptBoxInset)
									ui.Column(c.Key("handoff-prompt-section")).FillWidth().Gap(SpaceTight).Children(func() {
										ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(Space2).Children(func() {
											ui.Text(c, m.HandoffDraftLabel()).
												FontSize(12).
												Bold().
												TextColor(t.TextMuted).
												Grow(1)
											if ui.Button(c.Key("btn-handoff-refresh"), m.HandoffRegenerateBtn()).
												KeepFocus().
												Disabled(busy).
												Radius(RadiusMD).
												Padding(SpaceHair+1, SpaceSnug).
												Clicked() && !busy {
												app.handoffPromptDirty = false
												app.handoffPromptDraft = buildHandoffDraft(th, app.handoffGoalDraft, app.diffFiles, app.planSteps)
											}
										})
										ui.Box(c).
											FillWidth().
											Padding(EvenInset(promptBoxInset)).
											Background(spec.Tokens.CardBg).
											Border(1, spec.Tokens.HairlineBorder).
											Radius(promptBoxRadius).
											Children(func() {
												promptArea := ui.TextAreaBase(c.Key("handoff-prompt-input"), &app.handoffPromptDraft).
													Bind(&app.handoffPromptHandle).
													Label(m.HandoffDraftLabel()).
													ReadOnly(busy).
													Lines(promptMinLines, promptMaxLines).
													FillWidth().
													Padding(EvenInset(Space1)).
													Radius(promptInnerRadius).
													OnTextKey(func(k ui.TextKey) bool {
														if k.Key == ui.KeyEscape && k.Mods == 0 {
															if !busy {
																app.closeForkModal()
															}
															return true
														}
														if k.Key == ui.KeyEnter && k.Mods&(ui.Cmd|ui.Ctrl) != 0 && k.Mods&(ui.Shift|ui.Alt) == 0 {
															if !busy {
																app.handoffPromptDraft = k.Text()
																if strings.TrimSpace(app.handoffPromptDraft) != "" {
																	app.submitHandoffModal()
																}
															}
															return true
														}
														return false
													})
												if promptArea.Changed() && !busy {
													app.handoffPromptDirty = true
													app.forkModalErr = ""
												}
											})
									})
								} else {
									// Fork Input 1: Editable Title
									ui.Column(c.Key("fork-title-section")).FillWidth().Gap(6).Children(func() {
										ui.Text(c, m.ForkTitleLabel()).FontSize(12).Bold().TextColor(t.TextMuted)
										titleInp := ui.TextInput(c.Key("fork-title-input"), &app.forkTitleDraft).
											Bind(&app.forkTitleHandle).
											Placeholder(m.ForkTitlePlaceholder()).
											Label(m.ForkTitleLabel()).
											ReadOnly(busy).
											FillWidth().
											OnTextKey(func(k ui.TextKey) bool {
												if k.Key == ui.KeyEscape && k.Mods == 0 {
													if !busy {
														app.closeForkModal()
													}
													return true
												}
												if k.Key == ui.KeyEnter && k.Mods == 0 {
													if !busy {
														app.forkTitleDraft = k.Text()
														app.submitForkModal()
													}
													return true
												}
												return false
											})
										if app.forkTitleFocusPending {
											app.forkTitleFocusPending = false
											app.forkTitleHandle.Focus(c)
										}
										if titleInp.Changed() && !busy {
											app.forkModalErr = ""
										}
									})
								}

								// Shared Section: Workspace Destination (Same Checkout / New Isolated Worktree / Existing Worktrees)
								ui.Column(c.Key("fork-dest-section")).FillWidth().Gap(8).Children(func() {
									ui.Text(c, m.ForkDestinationLabel()).FontSize(12).Bold().TextColor(t.TextMuted)
									ui.Column(c.Key("fork-dest-group")).Role(ui.RoleRadioGroup).FillWidth().Gap(6).Children(func() {
										// Option A: Same Checkout
										sameSelected := app.forkDestMode == forkDestSame
										sameRow := ui.Column(c.Key("btn-fork-dest-same")).
											Role(ui.RoleRadio).
											Checked(sameSelected).
											Label(m.ForkDestSameCheckout()).
											Focusable().
											Disabled(busy).
											FillWidth().
											Padding(10, 12).
											Gap(3).
											Radius(8).
											Cursor(cardCursor).
											Transition(transitionInteractiveColors())
										if sameSelected {
											sameRow.Background(t.SurfaceHover).Border(1, t.Accent)
										} else if !busy && sameRow.Hovered() {
											sameRow.Background(t.SurfaceHover).Border(1, t.Border)
										} else {
											sameRow.Background(t.Surface).Border(1, t.Border)
										}
										if sameRow.Clicked() && !busy {
											app.forkDestMode = forkDestSame
											app.forkModalErr = ""
										}
										sameRow.Children(func() {
											ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
												ui.Text(c, m.ForkDestSameCheckout()).FontSize(13).Bold().TextColor(t.Text).Grow(1)
												if sameSelected {
													ui.Text(c, "✓").FontSize(12).Bold().TextColor(t.Accent)
												}
											})
											ui.Text(c, m.ForkDestSameCheckoutDesc(th.WorktreeName, th.SourceBranch())).
												FontSize(11).
												TextColor(t.TextMuted)
											if sameSelected && (!th.IsMainWorktree || th.SharedWorktreeCount > 1) {
												ui.Text(c, "⚠ "+m.ForkDestSharedCaution()).
													FontSize(11).
													TextColor(t.Text).
													Background(spec.BadgeWarning.Alpha(0.14)).
													Padding(3, 6).
													Radius(4)
											}
										})

										// Option B: New Isolated Worktree
										newSelected := app.forkDestMode == forkDestNewWorktree
										newRow := ui.Column(c.Key("btn-fork-dest-new")).
											Role(ui.RoleRadio).
											Checked(newSelected).
											Label(m.ForkDestNewWorktree()).
											Focusable().
											Disabled(busy).
											FillWidth().
											Padding(10, 12).
											Gap(3).
											Radius(8).
											Cursor(cardCursor).
											Transition(transitionInteractiveColors())
										if newSelected {
											newRow.Background(t.SurfaceHover).Border(1, t.Accent)
										} else if !busy && newRow.Hovered() {
											newRow.Background(t.SurfaceHover).Border(1, t.Border)
										} else {
											newRow.Background(t.Surface).Border(1, t.Border)
										}
										if newRow.Clicked() && !busy {
											app.forkDestMode = forkDestNewWorktree
											app.forkModalErr = ""
										}
										newRow.Children(func() {
											ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
												ui.Text(c, m.ForkDestNewWorktree()).FontSize(13).Bold().TextColor(t.Text).Grow(1)
												if newSelected {
													ui.Text(c, "✓").FontSize(12).Bold().TextColor(t.Accent)
												}
											})
											ui.Text(c, m.ForkDestNewWorktreeDesc()).
												FontSize(11).
												TextColor(t.TextMuted)
										})
										if newSelected {
											ui.Box(c.Key("fork-branch-input-wrap")).
												FillWidth().
												Padding(0, 0, 0, 12).
												Children(func() {
													branchInp := ui.TextInput(c.Key("fork-branch-input"), &app.forkBranchDraft).
														Placeholder(m.WorktreeNewBranchPlaceholder()).
														Label(m.WorktreeNewBranchPlaceholder()).
														ReadOnly(busy).
														FillWidth().
														OnTextKey(func(k ui.TextKey) bool {
															if k.Key == ui.KeyEscape && k.Mods == 0 {
																if !busy {
																	app.closeForkModal()
																}
																return true
															}
															if k.Key == ui.KeyEnter {
																if isHandoff {
																	if k.Mods&(ui.Cmd|ui.Ctrl) != 0 && k.Mods&(ui.Shift|ui.Alt) == 0 {
																		if !busy {
																			app.forkBranchDraft = k.Text()
																			if strings.TrimSpace(app.handoffPromptDraft) != "" {
																				app.submitHandoffModal()
																			}
																		}
																		return true
																	}
																	if k.Mods == 0 {
																		return true
																	}
																	return false
																}
																if k.Mods == 0 || (k.Mods&(ui.Cmd|ui.Ctrl) != 0 && k.Mods&(ui.Shift|ui.Alt) == 0) {
																	if !busy {
																		app.forkBranchDraft = k.Text()
																		app.submitForkModal()
																	}
																	return true
																}
															}
															return false
														})
													if branchInp.Changed() && !busy {
														app.forkModalErr = ""
													}
												})
										}

										// Option C: Selectable list of other existing worktrees in this project
										if len(otherWts) > 0 {
											ui.Text(c, m.ForkDestExistingLabel()).
												FontSize(11).
												Bold().
												TextColor(t.TextMuted).
												Padding(4, 2, 0, 2)
											ui.Column(c.Key("fork-existing-wt-list")).FillWidth().Gap(4).Children(func() {
												for _, wt := range otherWts {
													wt := wt
													wtSelected := app.forkDestMode == forkDestExistingWorktree && app.forkExistingWorktreeID == wt.ID
													shared := app.worktreeSessionCount(th.ProjectID, wt.ID)
													wtLabel := wt.Name
													if wt.Branch != "" {
														wtLabel = wt.Name + " (" + wt.Branch + ")"
													}
													wtRow := ui.Column(c.Key("btn-fork-wt-"+wt.ID)).
														Role(ui.RoleRadio).
														Checked(wtSelected).
														Label(wtLabel).
														Focusable().
														Disabled(busy).
														FillWidth().
														Padding(7, 10).
														Gap(5).
														Radius(6).
														Cursor(cardCursor).
														Transition(transitionInteractiveColors())
													if wtSelected {
														wtRow.Background(t.SurfaceHover).Border(1, t.Accent)
													} else if !busy && wtRow.Hovered() {
														wtRow.Background(t.SurfaceHover).Border(1, t.Border)
													} else {
														wtRow.Background(t.Surface).Border(1, t.Border)
													}
													if wtRow.Clicked() && !busy {
														app.forkDestMode = forkDestExistingWorktree
														app.forkExistingWorktreeID = wt.ID
														app.forkModalErr = ""
													}
													wtRow.Children(func() {
														ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
															ui.Text(c, "⊞ "+wt.Name).FontSize(12).Bold().TextColor(t.Text)
															if wt.Branch != "" {
																ui.Text(c, "⎇ "+wt.Branch).FontSize(11).TextColor(t.Accent).Grow(1).SingleLine().TruncateMiddle().MinWidth(0)
															} else {
																ui.Spacer(c)
															}
															if wt.IsMain {
																ui.Text(c, m.WorktreeBadgeMain()).
																	FontSize(10).
																	TextColor(t.TextMuted).
																	Background(spec.SidebarBg).
																	Padding(1, 5).
																	Radius(4)
															}
															if shared > 0 {
																ui.Text(c, m.WorktreeSharedCount(shared)).
																	FontSize(10).
																	TextColor(t.TextMuted).
																	Background(spec.SidebarBg).
																	Padding(2, 6).
																	Radius(999)
															}
															if wtSelected {
																ui.Text(c, "✓").FontSize(11).Bold().TextColor(t.Accent)
															}
														})
														if wtSelected && shared > 0 {
															ui.Text(c, "⚠ "+m.ForkDestExistingSharedCaution(shared)).
																FontSize(11).
																TextColor(t.Text).
																Background(spec.BadgeWarning.Alpha(0.14)).
																Padding(3, 6).
																Radius(4)
														}
													})
												}
											})
										}
									})
								})

								// Shared Section: Target Harness Pills + Mode badge
								ui.Column(c.Key("fork-harness-section")).FillWidth().Gap(8).Children(func() {
									ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Wrap().Children(func() {
										ui.Text(c, m.ForkTargetHarnessLabel()).FontSize(12).Bold().TextColor(t.TextMuted)
										if !isHandoff {
											if isNativeFork {
												ui.Text(c, m.ForkBadgeNative()).
													Key("fork-mode-badge").
													FontSize(10).
													Bold().
													TextColor(spec.BadgeSuccess).
													Background(spec.BadgeSuccess.Alpha(0.14)).
													Padding(2, 8).
													Radius(999)
											} else {
												ui.Text(c, m.ForkBadgePortableHandoff()).
													Key("fork-mode-badge").
													FontSize(10).
													Bold().
													TextColor(t.Accent).
													Background(t.Accent.Alpha(0.14)).
													Padding(2, 8).
													Radius(999)
											}
										}
									})
									ui.Row(c.Key("fork-harness-group")).Role(ui.RoleRadioGroup).FillWidth().Gap(6).Wrap().Children(func() {
										for _, hk := range structuredHarnesses {
											hk := hk
											selectable, available, displayName := app.harnessOptionStatus(th.HostID, hk)
											noNativeFork := !isHandoff && hk == th.Harness && !th.Capabilities.CanFork
											if noNativeFork {
												selectable = false
											}
											selected := app.forkTargetHarness == hk
											btn := ui.Button(c.Key("btn-fork-harness-"+string(hk)), string(hk)).
												Role(ui.RoleRadio).
												Checked(selected).
												Disabled(busy || !selectable).
												Padding(5, 12).
												Transition(transitionInteractiveColors())
											if !available {
												btn.Tooltip(m.ForkHarnessUnavailableTooltip(displayName))
											} else if noNativeFork {
												btn.Tooltip(m.ForkHarnessNoNativeForkTooltip(displayName))
											} else if displayName != "" && displayName != string(hk) {
												btn.Tooltip(displayName)
											}
											if selected {
												btn.Background(t.SurfaceHover).Border(1, t.Accent).TextColor(t.Text)
											}
											if btn.Clicked() && !busy && selectable {
												app.forkTargetHarness = hk
												app.forkModalErr = ""
											}
										}
									})
								})
							})
						})

					// Inline RoleAlert Error (pinned above footer so always visible without clipping buttons)
					if app.forkModalErr != "" {
						ui.Row(c.Key("fork-modal-error")).
							Role(ui.RoleAlert).
							FillWidth().
							Shrink(0).
							Padding(8, 10).
							Gap(8).
							AlignItems(ui.Center).
							Background(spec.BadgeDeletion.Alpha(0.10)).
							Border(1, spec.BadgeDeletion.Alpha(0.75)).
							Radius(8).
							Transition(transitionInlineBanner()).
							Children(func() {
								ui.Text(c, "⚠ "+app.forkModalErr).
									FontSize(12).
									TextColor(spec.BadgeDeletion).
									Grow(1).
									MinWidth(0)
							})
					}

					// Footer: Cancel + Submit
					ui.Row(c.Key("fork-modal-footer")).FillWidth().Shrink(0).Gap(8).Justify(ui.End).AlignItems(ui.Center).Children(func() {
						if ui.Button(c.Key("btn-fork-modal-cancel"), m.CommonCancel()).
							Disabled(busy).
							Padding(6, 14).
							Clicked() && !busy {
							app.closeForkModal()
						}
						if isHandoff {
							canCreate := strings.TrimSpace(app.handoffPromptDraft) != "" && !busy
							createLbl := m.HandoffCreateBtn()
							if busy {
								createLbl = m.HandoffCreatingBtn()
							}
							if ui.PrimaryButton(c.Key("btn-fork-modal-submit"), createLbl).
								Disabled(!canCreate).
								Padding(6, 16).
								Clicked() && canCreate {
								app.submitHandoffModal()
							}
						} else {
							submitLbl := m.ForkSubmitBtn()
							if busy {
								submitLbl = m.ForkSubmittingBtn()
							}
							if ui.PrimaryButton(c.Key("btn-fork-modal-submit"), submitLbl).
								Disabled(busy).
								Padding(6, 16).
								Clicked() && !busy {
								app.submitForkModal()
							}
						}
					})
				})
		})
	})
}
