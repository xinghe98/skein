package gui

import (
	"context"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
)

type whereBranchEntry struct {
	Key          string
	Name         string
	Secondary    string
	WorktreeID   string
	IsCurrent    bool
	IsDefault    bool
	IsWorktree   bool
	IsMainWT     bool
	SharedCount  int
}

func (app *App) openWherePopover() {
	if app.securityAlert != nil {
		return
	}
	th := app.activeThread()
	pg := app.activeProject()
	if th == nil && pg == nil {
		return
	}
	if app.sessionCreateInFlight {
		app.showToast(app.msgs().ComposerStartingSession(string(app.effectiveComposerHarness())), false)
		return
	}
	if th != nil {
		if reason := app.threadControlBlockedReason(th); reason != "" {
			app.showToastError(reason)
			return
		}
	} else if app.isActiveHostSyncing() {
		app.showToastError(app.msgs().TooltipSyncingBlocked())
		return
	}
	if app.wherePopoverOpen {
		app.closeWherePopover()
		return
	}
	app.dismissAllTransientOverlays(true)
	app.wherePopoverOpen = true
	app.whereSubmenu = ""
	app.whereBranchQuery = ""
	app.whereProjectQuery = ""
	app.whereSearchWasFocused = false
	app.worktreeSwitcherErr = ""
	app.vim.SetMode(vim.ModeOverlay)
	app.vim.SetContext(vim.CtxOverlay)
	if th != nil {
		app.refreshProjectBranchesAsync(th.HostID, th.ProjectID)
	} else if pg != nil {
		app.refreshProjectBranchesAsync(pg.HostID, pg.ID)
	}
}

func (app *App) closeWherePopover() {
	if !app.wherePopoverOpen || app.worktreeMoveInFlight {
		return
	}
	app.wherePopoverOpen = false
	app.whereSubmenu = ""
	app.whereBranchQuery = ""
	app.whereProjectQuery = ""
	app.whereSearchWasFocused = false
	app.worktreeSwitcherErr = ""
	app.returnFocusFromComposerPopover()
}

func (app *App) refreshProjectBranchesAsync(hostID, projectID string) {
	if app.pool == nil || strings.TrimSpace(projectID) == "" || !app.hasLivePoolHost(hostID) {
		return
	}
	resolvedHost := app.resolvePoolHostID(hostID)
	app.bgWG.Add(1)
	go func() {
		defer app.bgWG.Done()
		ctx, cancel := context.WithTimeout(app.bgCtx, 5*time.Second)
		defer cancel()
		if _, err := app.pool.ListBranches(ctx, resolvedHost, projectID); err == nil {
			app.poolDirty.Store(true)
			app.invalidateUI()
		}
	}()
}

func (app *App) buildWhereBranchEntries(th *threadItem) []whereBranchEntry {
	var pg *projectGroup
	var projectID string
	var wts []protocol.WorktreeInfo
	var curWTKey string
	var curBranch string

	if th != nil {
		projectID = th.ProjectID
		pg = app.projectByID(th.ProjectID)
		wts = app.projectWorktreesForThread(th)
		curWTKey = canonicalWorktreeKey(th.ProjectID, th.WorktreeID, wts)
		curBranch = th.SourceBranch()
	} else {
		pg = app.activeProject()
		if pg == nil {
			return nil
		}
		projectID = pg.ID
		wts = append(wts, pg.Worktrees...)
		if app.draftWorktreeID != "" {
			curWTKey = canonicalWorktreeKey(pg.ID, app.draftWorktreeID, wts)
		} else if !app.draftCreateWorktree {
			for _, wt := range wts {
				if wt.IsMain {
					curWTKey = canonicalWorktreeKey(pg.ID, wt.ID, wts)
					break
				}
			}
		}
		curBranch = strings.TrimSpace(app.draftWorktreeBranch)
		if curBranch == "" {
			curBranch = strings.TrimSpace(pg.DefaultBranch)
		}
	}

	defaultBranch := ""
	if pg != nil {
		defaultBranch = strings.TrimSpace(pg.DefaultBranch)
	}

	entries := make([]whereBranchEntry, 0, len(wts)+4)
	seenBranches := make(map[string]bool, len(wts)+4)
	seenWTs := make(map[string]bool, len(wts))

	for _, wt := range wts {
		if seenWTs[wt.ID] {
			continue
		}
		seenWTs[wt.ID] = true
		name := strings.TrimSpace(wt.Branch)
		secondary := ""
		if name == "" {
			name = strings.TrimSpace(wt.Name)
		} else if wtName := strings.TrimSpace(wt.Name); wtName != "" && wtName != name {
			secondary = wtName
		}
		if name == "" {
			name = wt.ID
		}
		if b := strings.TrimSpace(wt.Branch); b != "" {
			seenBranches[b] = true
		}
		isCurrent := curWTKey != "" && canonicalWorktreeKey(projectID, wt.ID, wts) == curWTKey
		isDef := wt.IsMain || (defaultBranch != "" && name == defaultBranch)
		entries = append(entries, whereBranchEntry{
			Key:         "wt-" + wt.ID,
			Name:        name,
			Secondary:   secondary,
			WorktreeID:  wt.ID,
			IsCurrent:   isCurrent,
			IsDefault:   isDef,
			IsWorktree:  !wt.IsMain,
			IsMainWT:    wt.IsMain,
			SharedCount: app.worktreeSessionCount(projectID, wt.ID),
		})
	}

	if pg != nil {
		for _, br := range pg.Branches {
			name := strings.TrimSpace(br.Name)
			if name == "" || seenBranches[name] {
				continue
			}
			if br.WorktreeID != "" && seenWTs[br.WorktreeID] {
				continue
			}
			seenBranches[name] = true
			isCurrent := (th != nil && br.Current && curBranch == name) || (th == nil && app.draftCreateWorktree && app.draftWorktreeBranch == name)
			entries = append(entries, whereBranchEntry{
				Key:        "br-" + name,
				Name:       name,
				WorktreeID: br.WorktreeID,
				IsCurrent:  isCurrent,
				IsDefault:  br.IsDefault || (defaultBranch != "" && name == defaultBranch),
				IsWorktree: br.WorktreeID != "",
			})
		}
	}

	return entries
}

func (app *App) formatWhereChipSegments(th *threadItem, compact, ultraCompact bool) (icon, display, full string) {
	m := app.msgs()
	var isMain bool
	var branch, proj, host string

	if th != nil {
		isMain = th.IsMainWorktree
		branch = strings.TrimSpace(th.SourceBranch())
		if branch == "" {
			branch = strings.TrimSpace(th.WorktreeName)
		}
		proj = strings.TrimSpace(th.ProjectName)
		host = strings.TrimSpace(th.HostCapsule)
	} else if pg := app.activeProject(); pg != nil {
		isMain = normalizeEnvMode(app.envMode) != "worktree" && !app.draftCreateWorktree
		if app.draftWorktreeID != "" {
			for _, wt := range pg.Worktrees {
				if wt.ID == app.draftWorktreeID {
					isMain = wt.IsMain
					branch = strings.TrimSpace(wt.Branch)
					if branch == "" {
						branch = strings.TrimSpace(wt.Name)
					}
					break
				}
			}
		}
		if branch == "" && app.draftWorktreeBranch != "" {
			branch = strings.TrimSpace(app.draftWorktreeBranch)
		}
		if branch == "" {
			branch = strings.TrimSpace(pg.DefaultBranch)
		}
		if branch == "" {
			for _, wt := range pg.Worktrees {
				if wt.IsMain && strings.TrimSpace(wt.Branch) != "" {
					branch = strings.TrimSpace(wt.Branch)
					break
				}
			}
		}
		proj = strings.TrimSpace(pg.Name)
		host = strings.TrimSpace(pg.HostCapsule)
	}

	icon = "⊞"
	if !isMain {
		icon = "⎇"
	}
	if branch == "" {
		branch = m.WhereBranchNoRef()
	}
	showHost := len(app.hosts) > 1 || (host != "" && !strings.EqualFold(host, "local"))

	fullParts := make([]string, 0, 3)
	if showHost && host != "" {
		fullParts = append(fullParts, host)
	}
	if proj != "" {
		fullParts = append(fullParts, proj)
	}
	fullParts = append(fullParts, branch)
	full = strings.Join(fullParts, " › ")

	switch {
	case ultraCompact:
		display = branch
	case compact:
		if proj != "" && proj != branch {
			display = proj + " › " + branch
		} else {
			display = branch
		}
	default:
		display = full
	}
	return icon, display, full
}

func (app *App) renderWhereChipAndPopover(c *ui.Context, spec ThemeSpec, th *threadItem, centerW float32, compact, ultraCompact bool) {
	if th == nil && app.activeProject() == nil {
		return
	}
	t := c.Theme()
	m := app.msgs()
	reg := app.vim.Registry()
	syncing := app.isActiveHostSyncing()
	running := app.isThreadRunning(th)
	starting := app.sessionCreateInFlight
	wtDisabled := running || syncing || app.worktreeMoveInFlight || starting

	icon, display, full := app.formatWhereChipSegments(th, compact, ultraCompact)

	wtTip := full + " — " + m.BranchToolbarSwitchWorktreeTooltip()
	if syncing {
		wtTip = m.TooltipSyncingBlocked()
	} else if running {
		wtTip = m.ErrSessionBusy()
	} else if app.worktreeMoveInFlight {
		wtTip = m.WorktreeMovingStatus()
	} else if starting {
		wtTip = m.ComposerStartingSession(string(app.effectiveComposerHarness()))
	}

	maxChipW := float32(320)
	if centerW > 0 {
		if ultraCompact {
			maxChipW = max(float32(96), centerW-240)
		} else if compact {
			maxChipW = max(float32(130), centerW-270)
		} else {
			maxChipW = min(float32(340), max(float32(180), centerW-340))
		}
	}

	padH := Space2
	if compact {
		padH = SpaceTight
	}

	trigger := ui.ButtonBase(c.Key("composer-where-chip")).
		Role(ui.RoleButton).
		Label(display).
		Tooltip(wtTip).
		KeepFocus().
		Disabled(wtDisabled).
		Height(26).
		MinWidth(0).
		MaxWidth(maxChipW).
		Padding(0, padH).
		Gap(Space1).
		Radius(RadiusLG).
		AlignItems(ui.Center).
		Transition(transitionInteractiveColors())
	if !wtDisabled {
		trigger.Cursor(ui.CursorPointer)
	}
	if app.wherePopoverOpen || (trigger.Hovered() && !wtDisabled) {
		trigger.Background(t.SurfaceHover)
	}

	isMainWT := icon == "⊞"
	iconCol := t.TextMuted
	textCol := t.TextMuted
	if !wtDisabled {
		if !isMainWT {
			iconCol = t.Accent
		}
		if app.wherePopoverOpen || trigger.Hovered() {
			textCol = t.Text
			if isMainWT {
				iconCol = t.Text
			}
		}
	}

	trigger.Children(func() {
		ui.Text(c, icon).FontSize(12).SingleLine().Shrink(0).TextColor(iconCol)
		ui.Text(c, display).
			FontSize(12).
			SingleLine().
			TruncateMiddle().
			MinWidth(0).
			TextColor(textCol)
		ui.Text(c, "▾").FontSize(10).SingleLine().Shrink(0).TextColor(t.TextMuted)
	})

	if trigger.Clicked() && !wtDisabled {
		_ = reg.Execute(actionSelectWorktree, nil)
	}

	// Quiet shared-worktree collision indicator next to the place chip.
	if th != nil && th.SharedWorktreeCount > 1 {
		warnTip := m.BranchToolbarSharedWorktreeTooltip(app.sharedWorktreeThreadTitles(th))
		if syncing {
			warnTip = m.TooltipSyncingBlocked()
		} else if running {
			warnTip = m.ErrSessionBusy()
		}
		warnFull := m.BranchToolbarSharedWorktreeWarning(th.SharedWorktreeCount)
		warnText := "⚠ " + warnFull
		if compact {
			warnText = "⚠"
		}
		warnBtn := ui.ButtonBase(c.Key("shared-worktree-warning")).
			Role(ui.RoleButton).
			Label("⚠ " + warnFull).
			Tooltip(warnTip).
			KeepFocus().
			Disabled(wtDisabled).
			Height(24).
			Padding(0, SpaceTight).
			Radius(RadiusPill).
			Background(spec.BadgeWarning.Alpha(0.14)).
			Border(1, spec.BadgeWarning.Alpha(0.65)).
			AlignItems(ui.Center)
		if !wtDisabled {
			warnBtn.Cursor(ui.CursorPointer)
		}
		warnBtn.Children(func() {
			ui.Text(c, warnText).FontSize(11).Bold().SingleLine().TextColor(t.Text)
		})
		if warnBtn.Clicked() && !wtDisabled {
			_ = reg.Execute(actionSelectWorktree, nil)
		}
	}

	if !app.wherePopoverOpen {
		return
	}

	pop := ui.PopoverBase(c, trigger, &app.wherePopoverOpen, func(panel ui.Element) {
		panel.Key("composer-where-popover").
			Label(m.WorktreeSwitcherTitle()).
			AttachTo(trigger, ui.AnchorTopStart, ui.AnchorBottomStart).
			Margin(0, 0, SpaceTight, 0).
			AttachEdgeMargin(Space2).
			Background(spec.Tokens.PopoverBg).
			Border(1, spec.Tokens.HairlineBorder).
			Radius(RadiusXL).
			Shadow(0, 10, 28, 0, spec.Tokens.ModalShadow)

		app.renderWhereRootMenu(c, spec, th)
	})

	if pop.Valid() {
		pop.Transition(transitionPopover())
	}
	if pop.Dismissed() {
		if app.worktreeMoveInFlight {
			app.wherePopoverOpen = true
		} else {
			app.whereSubmenu = ""
			app.whereBranchQuery = ""
			app.whereProjectQuery = ""
			app.whereSearchWasFocused = false
			app.worktreeSwitcherErr = ""
			app.returnFocusFromComposerPopover()
		}
	}
}

// clampedPopoverWidth computes an explicit pixel width clamped to the current
// window width instead of combining Width(...) with MaxWidthPercent(...) on a
// shrink-wrapped PopoverBase panel child (which leaves a right-side gap).
func clampedPopoverWidth(c *ui.Context, ideal float32) float32 {
	popW := ideal
	if winW, _ := c.Size(); winW > 0 {
		maxW := max(float32(220), winW-2*Space3)
		if popW > maxW {
			popW = maxW
		}
	}
	return popW
}

func (app *App) resolveCurrentWorktreeSummary(th *threadItem, entries []whereBranchEntry) (icon, name, secondary string) {
	m := app.msgs()
	for _, e := range entries {
		if !e.IsCurrent {
			continue
		}
		icon = "⎇"
		if e.IsMainWT {
			icon = "⊞"
		}
		name = e.Name
		secondary = e.Secondary
		if secondary == "" {
			if e.IsMainWT {
				secondary = m.WorktreeBadgeMain()
			} else if e.IsWorktree {
				secondary = m.WhereBranchWorktree()
			}
		}
		return icon, name, secondary
	}

	if th != nil {
		icon = "⎇"
		if th.IsMainWorktree {
			icon = "⊞"
		}
		name = strings.TrimSpace(th.SourceBranch())
		if name == "" {
			name = strings.TrimSpace(th.WorktreeName)
		}
		if name == "" {
			name = m.WhereBranchNoRef()
		}
		if wtName := strings.TrimSpace(th.WorktreeName); wtName != "" && wtName != name {
			secondary = wtName
		} else if th.IsMainWorktree {
			secondary = m.WorktreeBadgeMain()
		} else {
			secondary = m.WhereBranchWorktree()
		}
		return icon, name, secondary
	}

	if pg := app.activeProject(); pg != nil {
		if app.draftCreateWorktree {
			icon = "⎇"
			name = strings.TrimSpace(app.draftWorktreeBranch)
			if name == "" {
				name = m.WhereCreateAutoWorktree()
			}
			secondary = m.WhereBranchWorktree()
			return icon, name, secondary
		}
		icon = "⊞"
		if normalizeEnvMode(app.envMode) == "worktree" {
			icon = "⎇"
		}
		name = strings.TrimSpace(pg.DefaultBranch)
		if name == "" {
			name = strings.TrimSpace(pg.Name)
		}
		if name == "" {
			name = m.WhereBranchNoRef()
		}
		if icon == "⊞" {
			secondary = m.WorktreeBadgeMain()
		} else {
			secondary = m.WhereBranchWorktree()
		}
		return icon, name, secondary
	}

	return "", "", ""
}

func (app *App) renderWhereRootMenu(c *ui.Context, spec ThemeSpec, th *threadItem) {
	t := c.Theme()
	m := app.msgs()
	busy := app.worktreeMoveInFlight || app.sessionCreateInFlight
	popW := clampedPopoverWidth(c, 308)
	padV, padH := EvenInset(Space2)
	itemRadius := NestedRadius(RadiusXL, Space2)

	entries := app.buildWhereBranchEntries(th)
	curIcon, curName, curSecondary := app.resolveCurrentWorktreeSummary(th, entries)

	query := strings.TrimSpace(app.whereBranchQuery)
	qLower := strings.ToLower(query)
	filtered := make([]whereBranchEntry, 0, len(entries))
	exactMatch := false
	for _, e := range entries {
		if qLower != "" {
			if !strings.Contains(strings.ToLower(e.Name), qLower) && !strings.Contains(strings.ToLower(e.Secondary), qLower) {
				continue
			}
		}
		if query != "" && strings.EqualFold(e.Name, query) {
			exactMatch = true
		}
		filtered = append(filtered, e)
	}

	// Reserve right gutter for the slim overlay scrollbar only when the list
	// can overflow MaxHeight(200), keeping short lists flush & centered.
	estListH := SpaceHair * 2
	for i, item := range filtered {
		if i > 0 {
			estListH += SpaceHair
		}
		if item.Secondary != "" {
			estListH += 44
		} else {
			estListH += 32
		}
	}
	listRightPad := float32(0)
	if estListH > 196 {
		listRightPad = SpaceSnug
	}

	ui.Column(c.Key("composer-where-root")).
		Width(popW).
		Padding(padV, padH).
		Gap(SpaceTight).
		Children(func() {
			// 1. Header + Current worktree summary card
			ui.Column(c.Key("where-header-section")).
				FillWidth().
				Gap(Space1).
				Children(func() {
					ui.Row(c.Key("where-title-row")).
						FillWidth().
						Padding(SpaceHair, Space1, 0, Space1).
						AlignItems(ui.Center).
						Children(func() {
							ui.Text(c, m.WorktreeSwitcherTitle()).
								FontSize(11).
								Bold().
								SingleLine().
								TextColor(t.TextMuted)
						})

					if curName != "" {
						ui.Row(c.Key("where-current-worktree")).
							Role(ui.RoleGroup).
							Label(m.WhereBranchCurrent() + ": " + curName).
							FillWidth().
							Padding(SpaceTight, Space2).
							Gap(SpaceTight).
							Radius(itemRadius).
							Background(spec.Tokens.MenuSelectedBg).
							Border(1, spec.Tokens.HairlineBorder).
							AlignItems(ui.Center).
							Children(func() {
								ui.Text(c, curIcon).FontSize(12).Shrink(0).TextColor(t.Accent)
								ui.Column(c).Grow(1).MinWidth(0).Gap(0).Children(func() {
									ui.Text(c, curName).
										FontSize(12).
										Bold().
										SingleLine().
										TruncateMiddle().
										MinWidth(0).
										TextColor(t.Text)
									if curSecondary != "" && curSecondary != curName {
										ui.Text(c, curSecondary).
											FontSize(10).
											SingleLine().
											TruncateMiddle().
											MinWidth(0).
											TextColor(t.TextMuted)
									}
								})
								ui.Text(c, m.WhereBranchCurrent()).
									FontSize(10).
									Bold().
									SingleLine().
									Shrink(0).
									TextColor(t.Text).
									Background(t.Surface).
									Padding(1, SpaceTight).
									Radius(RadiusSM)
							})
					}
				})

			// 2. Branch & Worktree search field
			searchInp := ui.TextInput(c.Key("where-branch-search"), &app.whereBranchQuery).
				Bind(&app.whereBranchSearchHandle).
				Placeholder(m.WhereBranchSearch()).
				Label(m.WhereBranchSearch()).
				FillWidth().
				ReadOnly(busy).
				OnTextKey(func(k ui.TextKey) bool {
					if k.Key == ui.KeyEscape && k.Mods == 0 {
						if !busy {
							app.closeWherePopover()
						}
						return true
					}
					if k.Key == ui.KeyEnter && k.Mods == 0 {
						if !busy {
							app.whereBranchQuery = k.Text()
							trimmed := strings.TrimSpace(app.whereBranchQuery)
							if trimmed != "" {
								for _, item := range filtered {
									if strings.EqualFold(item.Name, trimmed) && item.WorktreeID != "" {
										app.moveActiveThreadWorktree(item.WorktreeID, false, "")
										return true
									}
								}
								app.moveActiveThreadWorktree("", true, trimmed)
							}
						}
						return true
					}
					return false
				})
			focused := app.whereBranchSearchHandle.Focused(c)
			if searchInp.PressedInside() || (focused && !app.whereSearchWasFocused) {
				app.vim.SetMode(vim.ModeInsert)
				app.vim.SetContext(vim.CtxOverlay)
			}
			app.whereSearchWasFocused = focused
			if searchInp.Changed() {
				app.worktreeSwitcherErr = ""
			}

			// 3. Scrollable Worktree & Branch switching list
			ui.Scroll(c.Key("where-branch-scroll")).
				FillWidth().
				MaxHeight(200).
				ScrollbarStyle(ui.ScrollbarStyle{
					TrackWidth: 8,
					ThumbWidth: 4,
					MinLength:  24,
					Thumb:      t.TextMuted.Alpha(0.32),
					Hover:      t.TextMuted.Alpha(0.55),
					Active:     t.TextMuted.Alpha(0.75),
				}).
				Children(func() {
					ui.Column(c).
						FillWidth().
						Padding(SpaceHair, listRightPad, SpaceHair, 0).
						Gap(SpaceHair).
						Children(func() {
							if len(filtered) == 0 {
								ui.Column(c).FillWidth().Padding(Space3, Space2).Gap(SpaceHair).AlignItems(ui.Center).Children(func() {
									if query != "" {
										ui.Text(c, m.WhereBranchNoMatches()).FontSize(11).Bold().TextColor(t.TextMuted)
										ui.Text(c, m.WhereBranchNoMatchesHint(query)).FontSize(11).TextColor(t.TextMuted)
									} else {
										ui.Text(c, m.WhereBranchNone()).FontSize(11).Bold().TextColor(t.TextMuted)
										ui.Text(c, m.WhereBranchNoneHint()).FontSize(11).TextColor(t.TextMuted)
									}
								})
								return
							}

							for _, item := range filtered {
								item := item
								row := ui.Row(c.Key("where-item-"+item.Key)).
									Role(ui.RoleOption).
									Label(item.Name).
									Checked(item.IsCurrent).
									Disabled(busy).
									Focusable().
									FillWidth().
									Padding(SpaceTight, Space2).
									Gap(SpaceTight).
									Radius(itemRadius).
									AlignItems(ui.Center).
									Transition(transitionInteractiveColors())
								if !busy {
									row.Cursor(ui.CursorPointer)
								}
								if item.IsCurrent {
									row.Background(spec.Tokens.MenuSelectedBg)
								} else if row.Hovered() && !busy {
									row.Background(t.SurfaceHover)
								}
								if row.Clicked() && !busy {
									if item.WorktreeID != "" {
										app.moveActiveThreadWorktree(item.WorktreeID, false, "")
									} else {
										app.moveActiveThreadWorktree("", true, item.Name)
									}
								}
								row.Children(func() {
									glyph := "⎇"
									gCol := t.TextMuted
									if item.IsMainWT {
										glyph = "⊞"
									}
									if item.IsCurrent {
										gCol = t.Accent
									}
									ui.Text(c, glyph).FontSize(11).Shrink(0).TextColor(gCol)
									ui.Column(c).Grow(1).MinWidth(0).Gap(0).Children(func() {
										ui.Text(c, item.Name).
											FontSize(12).
											SingleLine().
											TruncateMiddle().
											MinWidth(0).
											TextColor(t.Text)
										if item.Secondary != "" {
											ui.Text(c, item.Secondary).
												FontSize(10).
												SingleLine().
												TruncateMiddle().
												MinWidth(0).
												TextColor(t.TextMuted)
										}
									})
									if item.IsWorktree {
										ui.Text(c, m.WhereBranchWorktree()).
											FontSize(10).
											SingleLine().
											Shrink(0).
											TextColor(t.TextMuted).
											Background(t.Surface).
											Padding(1, 5).
											Radius(RadiusSM)
									} else if item.IsDefault {
										ui.Text(c, m.WhereBranchDefault()).
											FontSize(10).
											SingleLine().
											Shrink(0).
											TextColor(t.TextMuted).
											Background(t.Surface).
											Padding(1, 5).
											Radius(RadiusSM)
									}
									if item.SharedCount > 1 {
										ui.Text(c, m.WorktreeSharedCount(item.SharedCount)).
											FontSize(10).
											SingleLine().
											Shrink(0).
											TextColor(t.TextMuted)
									}
									if item.IsCurrent {
										ui.Text(c, "✓").FontSize(12).Bold().Shrink(0).TextColor(t.Accent)
									}
								})
							}
						})
				})

			// 4. Inline moving status / error card
			if busy {
				ui.Row(c.Key("where-moving-status")).
					Role(ui.RoleStatus).
					FillWidth().
					Padding(SpaceTight, Space2).
					Background(t.Accent.Alpha(0.14)).
					Radius(itemRadius).
					Transition(transitionInlineBanner()).
					Children(func() {
						ui.Text(c, m.WorktreeMovingStatus()).FontSize(11).Bold().TextColor(t.Accent)
					})
			}

			if app.worktreeSwitcherErr != "" {
				ui.Row(c.Key("where-popover-error")).
					Role(ui.RoleAlert).
					FillWidth().
					Padding(SpaceTight, Space2).
					Gap(SpaceTight).
					AlignItems(ui.Center).
					Background(spec.BadgeDeletion.Alpha(0.10)).
					Border(1, spec.BadgeDeletion.Alpha(0.75)).
					Radius(itemRadius).
					Transition(transitionInlineBanner()).
					Children(func() {
						ui.Text(c, "⚠ "+app.worktreeSwitcherErr).
							FontSize(11).
							TextColor(spec.BadgeDeletion).
							Grow(1).
							MinWidth(0)
					})
			}

			// 5. Divider + Create isolated worktree action
			if !exactMatch || query == "" {
				ui.Box(c).FillWidth().Height(1).Background(spec.Tokens.HairlineBorder)
				createLabel := m.WhereCreateAutoWorktree()
				createBranch := ""
				if query != "" {
					createLabel = m.WhereCreateNamedWorktree(query)
					createBranch = query
				}
				createRow := ui.Row(c.Key("btn-where-create-worktree")).
					Role(ui.RoleButton).
					Label(createLabel).
					Disabled(busy).
					Focusable().
					FillWidth().
					Padding(SpaceTight, Space2).
					Gap(SpaceTight).
					Radius(itemRadius).
					AlignItems(ui.Center).
					Transition(transitionInteractiveColors())
				if !busy {
					createRow.Cursor(ui.CursorPointer)
					if createRow.Hovered() {
						createRow.Background(t.SurfaceHover)
					}
				}
				if createRow.Clicked() && !busy {
					app.moveActiveThreadWorktree("", true, createBranch)
				}
				createRow.Children(func() {
					ui.Text(c, "+").FontSize(13).Bold().Shrink(0).TextColor(t.Accent)
					ui.Text(c, createLabel).
						FontSize(12).
						SingleLine().
						TruncateMiddle().
						MinWidth(0).
						TextColor(t.Text)
				})
			}
		})
}
