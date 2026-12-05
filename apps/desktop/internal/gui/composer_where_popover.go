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
	if th == nil {
		return
	}
	if reason := app.threadControlBlockedReason(th); reason != "" {
		app.showToastError(reason)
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
	app.refreshProjectBranchesAsync(th.HostID, th.ProjectID)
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
	app.returnToNormalFocus(vim.CtxChat)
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
	if th == nil {
		return nil
	}
	pg := app.projectByID(th.ProjectID)
	wts := app.projectWorktreesForThread(th)
	curWTKey := canonicalWorktreeKey(th.ProjectID, th.WorktreeID, wts)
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
		isCurrent := canonicalWorktreeKey(th.ProjectID, wt.ID, wts) == curWTKey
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
			SharedCount: app.worktreeSessionCount(th.ProjectID, wt.ID),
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
			entries = append(entries, whereBranchEntry{
				Key:        "br-" + name,
				Name:       name,
				WorktreeID: br.WorktreeID,
				IsCurrent:  br.Current && th.SourceBranch() == name,
				IsDefault:  br.IsDefault || (defaultBranch != "" && name == defaultBranch),
				IsWorktree: br.WorktreeID != "",
			})
		}
	}

	return entries
}

func (app *App) formatWhereChipSegments(th *threadItem, compact, ultraCompact bool) (icon, display, full string) {
	m := app.msgs()
	icon = "⊞"
	if !th.IsMainWorktree {
		icon = "⎇"
	}
	branch := strings.TrimSpace(th.SourceBranch())
	if branch == "" {
		branch = strings.TrimSpace(th.WorktreeName)
	}
	if branch == "" {
		branch = m.WhereBranchNoRef()
	}
	proj := strings.TrimSpace(th.ProjectName)
	host := strings.TrimSpace(th.HostCapsule)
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
	if th == nil {
		return
	}
	t := c.Theme()
	m := app.msgs()
	reg := app.vim.Registry()
	syncing := app.isActiveHostSyncing()
	running := app.isThreadRunning(th)
	wtDisabled := running || syncing || app.worktreeMoveInFlight

	icon, display, full := app.formatWhereChipSegments(th, compact, ultraCompact)

	wtTip := full + " — " + m.BranchToolbarSwitchWorktreeTooltip()
	if syncing {
		wtTip = m.TooltipSyncingBlocked()
	} else if running {
		wtTip = m.ErrSessionBusy()
	} else if app.worktreeMoveInFlight {
		wtTip = m.WorktreeMovingStatus()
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
		AlignItems(ui.Center)
	if !wtDisabled {
		trigger.Cursor(ui.CursorPointer)
	}
	if app.wherePopoverOpen || (trigger.Hovered() && !wtDisabled) {
		trigger.Background(t.SurfaceHover)
	}

	iconCol := t.TextMuted
	textCol := t.TextMuted
	if !wtDisabled {
		if !th.IsMainWorktree {
			iconCol = t.Accent
		}
		if app.wherePopoverOpen || trigger.Hovered() {
			textCol = t.Text
			if th.IsMainWorktree {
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
	if th.SharedWorktreeCount > 1 {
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
			AttachTo(trigger, ui.AnchorTopStart, ui.AnchorBottomStart).
			Margin(0, 0, SpaceTight, 0).
			AttachEdgeMargin(Space2).
			Background(spec.Tokens.PopoverBg).
			Border(1, spec.Tokens.HairlineBorder).
			Radius(RadiusXL).
			Shadow(0, 10, 28, 0, spec.Tokens.ModalShadow)

		if app.whereSubmenu != "" && !app.worktreeMoveInFlight && panel.OverlayShortcut(0, ui.KeyEscape) {
			app.whereSubmenu = ""
			app.whereProjectQuery = ""
		}

		switch app.whereSubmenu {
		case "host":
			app.renderWhereHostSubmenu(c, spec, th)
		case "project":
			app.renderWhereProjectSubmenu(c, spec, th)
		case "checkout":
			app.renderWhereCheckoutSubmenu(c, spec, th)
		default:
			app.renderWhereRootMenu(c, spec, th)
		}
	})

	if pop.Dismissed() {
		if app.worktreeMoveInFlight {
			app.wherePopoverOpen = true
		} else {
			app.whereSubmenu = ""
			app.whereBranchQuery = ""
			app.whereProjectQuery = ""
			app.whereSearchWasFocused = false
			app.worktreeSwitcherErr = ""
			app.returnToNormalFocus(vim.CtxChat)
		}
	}
}

func (app *App) renderWhereBackHeader(c *ui.Context, spec ThemeSpec, title string) {
	t := c.Theme()
	m := app.msgs()
	itemRadius := NestedRadius(RadiusXL, Space1)
	ui.Row(c.Key("where-sub-header")).
		FillWidth().
		Padding(Space1, Space1, SpaceHair, Space1).
		Gap(Space1).
		AlignItems(ui.Center).
		Children(func() {
			backBtn := ui.ButtonBase(c.Key("where-btn-back")).
				Role(ui.RoleButton).
				Label(m.WhereBack()).
				KeepFocus().
				Padding(Space1, SpaceTight).
				Radius(itemRadius).
				Cursor(ui.CursorPointer)
			if backBtn.Hovered() {
				backBtn.Background(t.SurfaceHover)
			}
			backBtn.Children(func() {
				ui.Text(c, "‹ "+m.WhereBack()).FontSize(12).SingleLine().TextColor(t.TextMuted)
			})
			if backBtn.Clicked() {
				app.whereSubmenu = ""
				app.whereProjectQuery = ""
			}
			ui.Text(c, title).FontSize(12).Bold().SingleLine().TextColor(t.Text)
		})
	ui.Box(c).FillWidth().Height(1).Margin(Space1, 0).Background(spec.Tokens.HairlineBorder)
}

func (app *App) renderWhereRootMenu(c *ui.Context, spec ThemeSpec, th *threadItem) {
	t := c.Theme()
	m := app.msgs()
	busy := app.worktreeMoveInFlight
	itemRadius := NestedRadius(RadiusXL, Space1)
	isWTMode := normalizeEnvMode(app.envMode) == "worktree"
	checkoutValue := m.WhereCheckoutLocal()
	checkoutIcon := "⊞"
	if isWTMode {
		checkoutValue = m.WhereCheckoutWorktree()
		checkoutIcon = "⎇"
	}

	entries := app.buildWhereBranchEntries(th)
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

	ui.Column(c.Key("composer-where-root")).
		Width(308).
		MaxWidthPercent(92).
		Padding(Space1).
		Gap(SpaceHair).
		Children(func() {
			// Section header: "Work in"
			ui.Text(c, m.WhereWorkIn()).
				FontSize(11).
				Bold().
				SingleLine().
				Padding(Space1, Space2, SpaceHair, Space2).
				TextColor(t.TextMuted)

			// 1. Host / Device row (shown when multiple hosts exist or on a remote host)
			showHostRow := len(app.hosts) > 1 || (th.HostCapsule != "" && !strings.EqualFold(th.HostCapsule, "local"))
			if showHostRow {
				hostClickable := len(app.hosts) > 1 && !busy
				hostRow := ui.Row(c.Key("where-row-host")).
					Role(ui.RoleButton).
					Label(m.WhereDeviceLabel() + " " + th.HostCapsule).
					Disabled(!hostClickable).
					Focusable().
					FillWidth().
					Padding(SpaceTight, Space2).
					Gap(Space2).
					Radius(itemRadius).
					AlignItems(ui.Center)
				if hostClickable {
					hostRow.Cursor(ui.CursorPointer)
					if hostRow.Hovered() {
						hostRow.Background(t.SurfaceHover)
					}
				}
				if hostRow.Clicked() && hostClickable {
					app.whereSubmenu = "host"
				}
				hostRow.Children(func() {
					ui.Text(c, "⬡").FontSize(12).Shrink(0).TextColor(t.TextMuted)
					ui.Text(c, m.WhereDeviceLabel()).FontSize(12).SingleLine().TextColor(t.TextMuted)
					ui.Spacer(c)
					ui.Text(c, th.HostCapsule).FontSize(12).SingleLine().TruncateMiddle().MinWidth(0).TextColor(t.Text)
					if hostClickable {
						ui.Text(c, "›").FontSize(13).Shrink(0).TextColor(t.TextMuted)
					}
				})
			}

			// 2. Project row
			projRow := ui.Row(c.Key("where-row-project")).
				Role(ui.RoleButton).
				Label(m.WhereProjectLabel() + " " + th.ProjectName).
				Disabled(busy).
				Focusable().
				FillWidth().
				Padding(SpaceTight, Space2).
				Gap(Space2).
				Radius(itemRadius).
				AlignItems(ui.Center)
			if !busy {
				projRow.Cursor(ui.CursorPointer)
				if projRow.Hovered() {
					projRow.Background(t.SurfaceHover)
				}
			}
			if projRow.Clicked() && !busy {
				app.whereSubmenu = "project"
				app.whereProjectQuery = ""
			}
			projRow.Children(func() {
				ui.Box(c).
					Size(18, 18).
					Radius(RadiusSM).
					Background(t.Accent.Alpha(0.16)).
					Center().
					Shrink(0).
					Children(func() {
						ui.Text(c, th.ProjectMonogram()).FontSize(10).Bold().TextColor(t.Accent)
					})
				ui.Text(c, m.WhereProjectLabel()).FontSize(12).SingleLine().TextColor(t.TextMuted)
				ui.Spacer(c)
				ui.Text(c, th.ProjectName).FontSize(12).Bold().SingleLine().TruncateMiddle().MinWidth(0).TextColor(t.Text)
				ui.Text(c, "›").FontSize(13).Shrink(0).TextColor(t.TextMuted)
			})

			// 3. Checkout row (Local checkout vs Worktree)
			checkoutRow := ui.Row(c.Key("where-row-checkout")).
				Role(ui.RoleButton).
				Label(m.WhereCheckoutLabel() + " " + checkoutValue).
				Disabled(busy).
				Focusable().
				FillWidth().
				Padding(SpaceTight, Space2).
				Gap(Space2).
				Radius(itemRadius).
				AlignItems(ui.Center)
			if !busy {
				checkoutRow.Cursor(ui.CursorPointer)
				if checkoutRow.Hovered() {
					checkoutRow.Background(t.SurfaceHover)
				}
			}
			if checkoutRow.Clicked() && !busy {
				app.whereSubmenu = "checkout"
			}
			checkoutRow.Children(func() {
				icCol := t.TextMuted
				if isWTMode {
					icCol = t.Accent
				}
				ui.Text(c, checkoutIcon).FontSize(12).Shrink(0).TextColor(icCol)
				ui.Text(c, m.WhereCheckoutLabel()).FontSize(12).SingleLine().TextColor(t.TextMuted)
				ui.Spacer(c)
				ui.Text(c, checkoutValue).FontSize(12).SingleLine().TextColor(t.Text)
				ui.Text(c, "›").FontSize(13).Shrink(0).TextColor(t.TextMuted)
			})

			ui.Box(c).FillWidth().Height(1).Margin(Space1, 0).Background(spec.Tokens.HairlineBorder)

			// 4. Branch & Worktree search field
			ui.Box(c).FillWidth().Padding(SpaceHair, Space1).Children(func() {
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
			})

			// 5. Scrollable Branches & Worktrees list
			ui.Scroll(c.Key("where-branch-scroll")).
				FillWidth().
				MaxHeight(200).
				Children(func() {
					ui.Column(c).FillWidth().Gap(SpaceHair).Children(func() {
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
								AlignItems(ui.Center)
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

			// 6. Inline moving status / error card
			if busy {
				ui.Row(c.Key("where-moving-status")).
					Role(ui.RoleStatus).
					FillWidth().
					Padding(SpaceTight, Space2).
					Background(t.Accent.Alpha(0.14)).
					Radius(itemRadius).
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
					Children(func() {
						ui.Text(c, "⚠ "+app.worktreeSwitcherErr).
							FontSize(11).
							TextColor(spec.BadgeDeletion).
							Grow(1).
							MinWidth(0)
					})
			}

			// 7. Divider + Create isolated worktree action
			if !exactMatch || query == "" {
				ui.Box(c).FillWidth().Height(1).Margin(Space1, 0).Background(spec.Tokens.HairlineBorder)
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
					AlignItems(ui.Center)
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

func (app *App) renderWhereCheckoutSubmenu(c *ui.Context, spec ThemeSpec, _ *threadItem) {
	t := c.Theme()
	m := app.msgs()
	itemRadius := NestedRadius(RadiusXL, Space1)
	isWT := normalizeEnvMode(app.envMode) == "worktree"

	ui.Column(c.Key("composer-where-checkout")).
		Width(308).
		MaxWidthPercent(92).
		Padding(Space1).
		Gap(SpaceHair).
		Children(func() {
			app.renderWhereBackHeader(c, spec, m.WhereCheckoutLabel())

			options := []struct {
				key      string
				mode     string
				glyph    string
				title    string
				hint     string
				toastLbl string
				selected bool
			}{
				{
					key:      "where-checkout-local",
					mode:     "local",
					glyph:    "⊞",
					title:    m.WhereCheckoutLocal(),
					hint:     m.WhereCheckoutLocalHint(),
					toastLbl: m.EnvModeLocal(),
					selected: !isWT,
				},
				{
					key:      "where-checkout-worktree",
					mode:     "worktree",
					glyph:    "⎇",
					title:    m.WhereCheckoutWorktree(),
					hint:     m.WhereCheckoutWorktreeHint(),
					toastLbl: m.EnvModeWorktree(),
					selected: isWT,
				},
			}

			for _, opt := range options {
				opt := opt
				row := ui.Row(c.Key(opt.key)).
					Role(ui.RoleOption).
					Label(opt.title).
					Checked(opt.selected).
					Focusable().
					FillWidth().
					Padding(SpaceTight, Space2).
					Gap(Space2).
					Radius(itemRadius).
					AlignItems(ui.Start).
					Cursor(ui.CursorPointer)
				if opt.selected {
					row.Background(spec.Tokens.MenuSelectedBg)
				} else if row.Hovered() {
					row.Background(t.SurfaceHover)
				}
				if row.Clicked() {
					app.setDefaultEnvModePreference(opt.mode)
					app.showToast(m.ToastEnvModeChanged(opt.toastLbl), false)
					app.whereSubmenu = ""
				}
				row.Children(func() {
					gCol := t.TextMuted
					if opt.selected {
						gCol = t.Accent
					}
					ui.Text(c, opt.glyph).FontSize(13).Shrink(0).Padding(1, 0, 0, 0).TextColor(gCol)
					ui.Column(c).Grow(1).MinWidth(0).Gap(SpaceHair).Children(func() {
						ui.Text(c, opt.title).FontSize(13).Bold().TextColor(t.Text)
						ui.Text(c, opt.hint).FontSize(11).TextColor(t.TextMuted)
					})
					if opt.selected {
						ui.Text(c, "✓").FontSize(12).Bold().Shrink(0).Padding(1, 0, 0, 0).TextColor(t.Accent)
					}
				})
			}
		})
}

func (app *App) renderWhereProjectSubmenu(c *ui.Context, spec ThemeSpec, th *threadItem) {
	t := c.Theme()
	m := app.msgs()
	itemRadius := NestedRadius(RadiusXL, Space1)
	qLower := strings.ToLower(strings.TrimSpace(app.whereProjectQuery))

	ui.Column(c.Key("composer-where-project")).
		Width(308).
		MaxWidthPercent(92).
		Padding(Space1).
		Gap(SpaceHair).
		Children(func() {
			app.renderWhereBackHeader(c, spec, m.WhereProjectLabel())

			ui.Box(c).FillWidth().Padding(SpaceHair, Space1).Children(func() {
				searchInp := ui.TextInput(c.Key("where-project-search"), &app.whereProjectQuery).
					Bind(&app.whereProjectSearchHandle).
					Placeholder(m.WhereProjectSearch()).
					Label(m.WhereProjectSearch()).
					FillWidth().
					OnTextKey(func(k ui.TextKey) bool {
						if k.Key == ui.KeyEscape && k.Mods == 0 {
							app.whereSubmenu = ""
							app.whereProjectQuery = ""
							return true
						}
						return false
					})
				if searchInp.PressedInside() || app.whereProjectSearchHandle.Focused(c) {
					app.vim.SetMode(vim.ModeInsert)
					app.vim.SetContext(vim.CtxOverlay)
				}
			})

			ui.Scroll(c.Key("where-project-scroll")).
				FillWidth().
				MaxHeight(200).
				Children(func() {
					ui.Column(c).FillWidth().Gap(SpaceHair).Children(func() {
						for idx, pg := range app.projects {
							idx, pg := idx, pg
							if qLower != "" && !strings.Contains(strings.ToLower(pg.Name), qLower) && !strings.Contains(strings.ToLower(pg.RootPath), qLower) {
								continue
							}
							isCurrent := th != nil && th.ProjectID == pg.ID
							row := ui.Row(c.Key("where-proj-"+pg.ID)).
								Role(ui.RoleOption).
								Label(pg.Name).
								Checked(isCurrent).
								Focusable().
								FillWidth().
								Padding(SpaceTight, Space2).
								Gap(Space2).
								Radius(itemRadius).
								AlignItems(ui.Center).
								Cursor(ui.CursorPointer)
							if isCurrent {
								row.Background(spec.Tokens.MenuSelectedBg)
							} else if row.Hovered() {
								row.Background(t.SurfaceHover)
							}
							if row.Clicked() {
								app.selectedProjIdx = idx
								if len(pg.Threads) > 0 {
									app.selectActiveThread(pg.Threads[0])
								} else {
									app.createNewThread(idx)
								}
								app.closeWherePopover()
							}
							row.Children(func() {
								ui.Column(c).Grow(1).MinWidth(0).Gap(0).Children(func() {
									ui.Text(c, pg.Name).FontSize(12).Bold().SingleLine().TruncateMiddle().TextColor(t.Text)
									if pg.RootPath != "" {
										ui.Text(c, pg.RootPath).FontSize(10).SingleLine().TruncateMiddle().TextColor(t.TextMuted)
									}
								})
								if isCurrent {
									ui.Text(c, "✓").FontSize(12).Bold().Shrink(0).TextColor(t.Accent)
								}
							})
						}
					})
				})

			ui.Box(c).FillWidth().Height(1).Margin(Space1, 0).Background(spec.Tokens.HairlineBorder)

			newProjRow := ui.Row(c.Key("where-btn-new-project")).
				Role(ui.RoleButton).
				Label(m.WhereProjectNew()).
				Focusable().
				FillWidth().
				Padding(SpaceTight, Space2).
				Gap(SpaceTight).
				Radius(itemRadius).
				AlignItems(ui.Center).
				Cursor(ui.CursorPointer)
			if newProjRow.Hovered() {
				newProjRow.Background(t.SurfaceHover)
			}
			if newProjRow.Clicked() {
				app.wherePopoverOpen = false
				app.whereSubmenu = ""
				app.openProjectModal(false)
			}
			newProjRow.Children(func() {
				ui.Text(c, "+").FontSize(13).Bold().Shrink(0).TextColor(t.Accent)
				ui.Text(c, m.WhereProjectNew()).FontSize(12).SingleLine().TextColor(t.Text)
			})
		})
}

func (app *App) renderWhereHostSubmenu(c *ui.Context, spec ThemeSpec, th *threadItem) {
	t := c.Theme()
	m := app.msgs()
	itemRadius := NestedRadius(RadiusXL, Space1)

	ui.Column(c.Key("composer-where-host")).
		Width(308).
		MaxWidthPercent(92).
		Padding(Space1).
		Gap(SpaceHair).
		Children(func() {
			app.renderWhereBackHeader(c, spec, m.WhereDeviceLabel())

			for _, hs := range app.hosts {
				hs := hs
				isCurrent := th != nil && app.resolvePoolHostID(th.HostID) == hs.Host.ID
				label := formatHostCapsule(hs)
				online := hs.Host.Connected
				row := ui.Row(c.Key("where-host-"+hs.Host.ID)).
					Role(ui.RoleOption).
					Label(label).
					Checked(isCurrent).
					Disabled(!online).
					Focusable().
					FillWidth().
					Padding(SpaceTight, Space2).
					Gap(Space2).
					Radius(itemRadius).
					AlignItems(ui.Center)
				if online {
					row.Cursor(ui.CursorPointer)
					if isCurrent {
						row.Background(spec.Tokens.MenuSelectedBg)
					} else if row.Hovered() {
						row.Background(t.SurfaceHover)
					}
				}
				if row.Clicked() && online {
					for idx, pg := range app.projects {
						if app.resolvePoolHostID(pg.HostID) == hs.Host.ID {
							app.selectedProjIdx = idx
							if len(pg.Threads) > 0 {
								app.selectActiveThread(pg.Threads[0])
							}
							break
						}
					}
					app.closeWherePopover()
				}
				row.Children(func() {
					dotCol := t.TextMuted
					if online {
						dotCol = spec.BadgeSuccess
					}
					ui.Text(c, "●").FontSize(9).Shrink(0).TextColor(dotCol)
					ui.Text(c, label).FontSize(12).SingleLine().TruncateMiddle().Grow(1).MinWidth(0).TextColor(t.Text)
					if hs.Host.Mode == protocol.TransportLocal {
						ui.Text(c, m.WhereDeviceYou()).
							FontSize(10).
							TextColor(t.TextMuted).
							Background(t.Surface).
							Padding(1, 5).
							Radius(RadiusSM)
					} else if !online {
						ui.Text(c, m.WhereDeviceOffline()).
							FontSize(10).
							TextColor(t.TextMuted)
					}
					if isCurrent {
						ui.Text(c, "✓").FontSize(12).Bold().Shrink(0).TextColor(t.Accent)
					}
				})
			}
		})
}
