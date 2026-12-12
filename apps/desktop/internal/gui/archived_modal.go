package gui

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
)

// IsArchivedModalOpen reports whether the Archived Sessions viewer modal is open.
func (app *App) IsArchivedModalOpen() bool {
	return app != nil && ensureBool(&app.archivedModalOpen).Peek()
}

func (app *App) openArchivedModal() {
	if app.securityAlert != nil {
		return
	}
	app.capturePrevOverlayContext()
	app.dismissAllTransientOverlays(true)
	ensureBool(&app.archivedModalOpen).Set(true)
	ensureString(&app.archivedQuery).Set("")
	app.archivedFocusPending = true
	app.vim.SetMode(vim.ModeOverlay)
	app.vim.SetContext(vim.CtxOverlay)
	app.refreshArchivedThreads()
	app.notifyOverlay()
	app.notifyArchived()
	app.notifyVim()
}

func (app *App) closeArchivedModal() {
	if !ensureBool(&app.archivedModalOpen).Peek() {
		return
	}
	ensureBool(&app.archivedModalOpen).Set(false)
	app.returnToNormalFocus(app.restoredOverlayContext())
	app.notifyOverlay()
	app.notifyArchived()
}

func sortArchivedThreadsDesc(list []*threadItem) {
	sort.Slice(list, func(i, j int) bool {
		a, b := list[i], list[j]
		if !a.UpdatedAt.Equal(b.UpdatedAt) {
			return a.UpdatedAt.After(b.UpdatedAt)
		}
		if !a.CreatedAt.Equal(b.CreatedAt) {
			return a.CreatedAt.After(b.CreatedAt)
		}
		return a.ID < b.ID
	})
}

func (app *App) upsertArchivedThreadLocal(th *threadItem) {
	if th == nil || strings.TrimSpace(th.ID) == "" {
		return
	}
	cp := *th
	if cp.Age == "" && !cp.UpdatedAt.IsZero() {
		cp.Age = formatRelativeAge(cp.UpdatedAt)
	}
	for i, existing := range app.archivedThreads {
		if existing != nil && existing.ID == cp.ID {
			app.archivedThreads[i] = &cp
			sortArchivedThreadsDesc(app.archivedThreads)
			return
		}
	}
	app.archivedThreads = append(app.archivedThreads, &cp)
	sortArchivedThreadsDesc(app.archivedThreads)
}

func (app *App) removeArchivedThreadLocal(sessionID string) bool {
	if sessionID == "" {
		return false
	}
	for i, existing := range app.archivedThreads {
		if existing != nil && existing.ID == sessionID {
			app.archivedThreads = append(app.archivedThreads[:i], app.archivedThreads[i+1:]...)
			return true
		}
	}
	return false
}

func (app *App) refreshArchivedThreads() {
	if app == nil {
		return
	}
	if app.pool == nil {
		sortArchivedThreadsDesc(app.archivedThreads)
		app.archivedLoading = false
		app.notifyArchived()
		return
	}

	seq := app.archivedFetchSeq.Add(1)
	app.archivedLoading = true
	app.notifyArchived()

	app.bgWG.Add(1)
	go func(fetchSeq uint64) {
		defer app.bgWG.Done()
		ctx, cancel := context.WithTimeout(app.bgCtx, 8*time.Second)
		defer cancel()
		items := app.fetchArchivedThreadsFromPool(ctx)
		app.poolMu.Lock()
		if fetchSeq >= app.pendingArchivedSeq {
			app.pendingArchivedThreads = items
			app.pendingArchivedSeq = fetchSeq
			app.pendingArchivedDone = true
		}
		app.poolMu.Unlock()
		app.invalidateUI()
	}(seq)
}

func (app *App) fetchArchivedThreadsFromPool(ctx context.Context) []*threadItem {
	if app == nil || app.pool == nil {
		return nil
	}
	snap := app.pool.Snapshot()
	hostIDs := make([]string, 0, len(snap.Hosts))
	seenHost := make(map[string]bool, len(snap.Hosts))
	for _, hs := range snap.Hosts {
		hid := strings.TrimSpace(hs.Host.ID)
		if hid == "" || seenHost[hid] {
			continue
		}
		if hs.Phase == client.PhaseLive || hs.Host.Connected {
			seenHost[hid] = true
			hostIDs = append(hostIDs, hid)
		}
	}

	byID := make(map[string]*threadItem)
	for _, hid := range hostIDs {
		sessions, err := app.pool.ListSessions(ctx, hid, "", true)
		if err != nil {
			continue
		}
		latestSnap := app.pool.Snapshot()
		hostCapsule := hid
		if hs, ok := latestSnap.HostByID(hid); ok && strings.TrimSpace(hs.Host.Name) != "" {
			hostCapsule = strings.TrimSpace(hs.Host.Name)
		}
		for _, sess := range sessions {
			if !sess.Archived || strings.TrimSpace(sess.ID) == "" {
				continue
			}
			item := archivedThreadItemFromSession(sess, hid, hostCapsule, latestSnap)
			byID[item.ID] = item
		}
	}

	out := make([]*threadItem, 0, len(byID))
	for _, item := range byID {
		out = append(out, item)
	}
	sortArchivedThreadsDesc(out)
	return out
}

func archivedThreadItemFromSession(
	sess protocol.Session,
	hostID string,
	hostCapsule string,
	snap client.StateSnapshot,
) *threadItem {
	projName := ""
	iconHash := ""
	iconB64 := ""
	branchName := ""
	baseBranch := ""
	wtName := ""
	wtPath := ""
	isMainWT := sess.WorktreeID == ""

	for _, proj := range snap.Projects {
		if proj.ID != sess.ProjectID {
			continue
		}
		projName = strings.TrimSpace(proj.Name)
		iconHash = proj.IconHash
		iconB64 = proj.IconPNGBase64
		baseBranch = proj.DefaultBranch
		if branchName == "" {
			branchName = proj.DefaultBranch
		}
		break
	}
	for _, wt := range snap.Worktrees[sess.ProjectID] {
		if wt.ID == sess.WorktreeID || (sess.WorktreeID == "" && wt.IsMain) {
			wtName = wt.Name
			wtPath = wt.Path
			branchName = wt.Branch
			if wt.BaseBranch != "" {
				baseBranch = wt.BaseBranch
			}
			isMainWT = wt.IsMain
			break
		}
	}

	var srcCtx *protocol.SessionSourceContext
	if sess.SourceContext != nil {
		cp := *sess.SourceContext
		srcCtx = &cp
		if branchName == "" && strings.TrimSpace(cp.Branch) != "" {
			branchName = strings.TrimSpace(cp.Branch)
		}
	}
	if branchName == "" {
		branchName = "main"
	}

	title := strings.TrimSpace(sess.Title)
	if title == "" {
		title = sess.ID
	}

	effHostID := strings.TrimSpace(sess.HostID)
	if effHostID == "" {
		effHostID = hostID
	}

	return &threadItem{
		ID:              sess.ID,
		ProjectID:       sess.ProjectID,
		ProjectName:     projName,
		IconPNGBase64:   iconB64,
		IconHash:        iconHash,
		HostID:          effHostID,
		HostCapsule:     hostCapsule,
		ParentSessionID: strings.TrimSpace(sess.ParentSessionID),
		WorktreeID:      sess.WorktreeID,
		WorktreeName:    wtName,
		WorktreePath:    wtPath,
		BranchName:      branchName,
		BaseBranch:      baseBranch,
		IsMainWorktree:  isMainWT,
		Title:           title,
		Age:             formatRelativeAge(sess.UpdatedAt),
		CreatedAt:       sess.CreatedAt,
		UpdatedAt:       sess.UpdatedAt,
		Harness:         sess.Harness,
		ModelLabel:      sess.Model,
		ReasoningEffort: sess.ReasoningEffort,
		AccessMode:      sess.AccessMode,
		Status:          sess.Status,
		Unread:          sess.Unread,
		Muted:           sess.Muted,
		Capabilities:    sess.Capabilities,
		SourceContext:   srcCtx,
	}
}

func (app *App) drainPendingArchivedResult() {
	if app == nil {
		return
	}
	app.poolMu.Lock()
	done := app.pendingArchivedDone
	seq := app.pendingArchivedSeq
	items := app.pendingArchivedThreads
	if done {
		app.pendingArchivedDone = false
		app.pendingArchivedThreads = nil
	}
	app.poolMu.Unlock()

	if !done {
		return
	}
	// Only apply if no newer optimistic local mutation or newer fetch superseded this response.
	if seq == app.archivedFetchSeq.Load() {
		app.archivedThreads = items
		app.archivedLoading = false
		app.notifyArchived()
		app.notifySidebar()
		app.notifyOverlay()
	}
}

func filterArchivedThreads(items []*threadItem, rawQuery string) []*threadItem {
	q := strings.ToLower(strings.TrimSpace(rawQuery))
	if q == "" {
		return items
	}
	out := make([]*threadItem, 0, len(items))
	for _, th := range items {
		if th == nil {
			continue
		}
		if strings.Contains(strings.ToLower(th.Title), q) ||
			strings.Contains(strings.ToLower(th.ProjectName), q) ||
			strings.Contains(strings.ToLower(th.SourceBranch()), q) ||
			strings.Contains(strings.ToLower(string(th.Harness)), q) ||
			strings.Contains(strings.ToLower(th.HostCapsule), q) {
			out = append(out, th)
		}
	}
	return out
}

func (app *App) renderArchivedSessionsModal(_ ThemeSpec) {
	open := ensureBool(&app.archivedModalOpen)
	onSignalFall(open, func() {
		if app.vim.Mode() == vim.ModeOverlay &&
			!app.flashActive &&
			app.securityAlert == nil &&
			!app.projectModalOpen.Peek() &&
			!app.deleteConfirmOpen.Peek() &&
			!app.remoteModalOpen.Peek() {
			app.returnToNormalFocus(app.restoredOverlayContext())
		}
		app.notifyOverlay()
		app.notifyArchived()
	})

	ui.DialogBase(open, func(backdrop, panel ui.Element) {
		querySig := ensureString(&app.archivedQuery)

		backdrop.Key("archived-modal-backdrop").
			Style(
				style.Padding(style.Pad(Space5)),
				transitionModalBackdrop().attr(),
				style.Background(func() style.Color {
					app.themeRev.Get()
					return app.currentTheme().Tokens.BackdropScrim
				}),
			).
			OnClick(func() {
				app.closeArchivedModal()
			})
		backdrop.OverlayShortcut(0, ui.KeyEscape, func() {
			app.closeArchivedModal()
		})

		panel.Key("archived-modal-panel").
			Role(ui.RoleDialog).
			Label(func() string {
				app.shellRev.Get()
				return app.msgs().ArchivedSessionsTitle()
			}).
			OnClick(func() {})
		animateModalPanelEnter(panel)
		panel.Style(
			style.Width(680),
			style.MaxWidth(style.Percent(92)),
			style.Height(540),
			style.MaxHeight(style.Percent(88)),
			style.Padding(Space4),
			style.Gap(Space3),
			style.BorderWidth(1),
			style.Radius(RadiusCard),
			style.Dynamic(func() style.Attr {
				app.themeRev.Get()
				spec := app.currentTheme()
				return style.Of(
					style.Background(spec.ComposerBg),
					style.BorderColor(spec.Tokens.HairlineBorder),
					style.Shadow(style.BoxShadow{X: 0, Y: 12, Blur: 32, Spread: 0, Color: spec.Tokens.ModalShadow}),
				)
			}),
		)

		// 1. Header: [archive icon] Title [count pill]   [refresh] [close]
		ui.Row().Key("archived-modal-header").
			Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(Space2)).
			Children(func() {
				ui.Icon(iconArchive).Style(
					style.Width(16),
					style.Height(16),
					style.NoShrink(true),
					style.TextColor(style.Palette.TextMuted),
				)
				ui.Text(func() string {
					app.shellRev.Get()
					return app.msgs().ArchivedSessionsTitle()
				}).Style(
					style.FontSize(14),
					style.FontWeight(style.Bold),
					style.SingleLine(true),
					style.TextColor(style.Palette.Text),
				)
				ui.Text(func() string {
					app.archivedRev.Get()
					return fmt.Sprintf("%d", len(app.archivedThreads))
				}).Key("archived-modal-count").
					Style(
						style.FontSize(11),
						style.FontFeatures("tnum"),
						style.SingleLine(true),
						style.NoShrink(true),
						style.TextColor(style.Palette.TextMuted),
						style.Padding(1, 7),
						style.Radius(RadiusPill),
						style.Background(func() style.Color {
							app.themeRev.Get()
							return app.currentTheme().Tokens.TrayBg
						}),
					)

				ui.Spacer()

				refreshBtn := ui.ButtonBase().Key("btn-archived-refresh").
					Role(ui.RoleButton).
					Group().
					Label(func() string {
						app.shellRev.Get()
						return app.msgs().UsageRefreshBtn()
					}).
					Tooltip(func() string {
						app.shellRev.Get()
						return app.msgs().UsageRefreshBtn()
					}).
					KeepFocus().
					Style(
						style.Width(28),
						style.Height(28),
						style.Radius(RadiusMD),
						style.Align(style.Center),
						style.Justify(style.Center),
						style.Cursor(style.CursorPointer),
						style.NoShrink(true),
						transitionInteractiveColors().attr(),
						style.Hover(style.Background(style.Palette.SurfaceHover)),
						style.Pressed(style.Background(style.Palette.SurfaceHover)),
					)
				refreshBtn.Children(func() {
					ui.Icon(iconRefreshCw).Style(
						style.Width(14),
						style.Height(14),
						style.TextColor(style.Palette.TextMuted),
						style.GroupHover(style.TextColor(style.Palette.Text)),
					)
				})
				refreshBtn.OnClick(func() {
					app.refreshArchivedThreads()
				})

				closeBtn := ui.ButtonBase().Key("btn-archived-close").
					Role(ui.RoleButton).
					Group().
					Label(func() string {
						app.shellRev.Get()
						return app.msgs().RemoteModalClose()
					}).
					Tooltip(func() string {
						app.shellRev.Get()
						return app.msgs().RemoteModalClose()
					}).
					KeepFocus().
					Style(
						style.Width(28),
						style.Height(28),
						style.Radius(RadiusMD),
						style.Align(style.Center),
						style.Justify(style.Center),
						style.Cursor(style.CursorPointer),
						style.NoShrink(true),
						transitionInteractiveColors().attr(),
						style.Hover(style.Background(style.Palette.SurfaceHover)),
						style.Pressed(style.Background(style.Palette.SurfaceHover)),
					)
				closeBtn.Children(func() {
					ui.Text("✕").Style(
						style.FontSize(12),
						style.TextColor(style.Palette.TextMuted),
						style.GroupHover(style.TextColor(style.Palette.Text)),
					)
				})
				closeBtn.OnClick(func() {
					app.closeArchivedModal()
				})
			})

		// 2. Search filter bar
		ui.Row().Key("archived-modal-search-box").
			Group().
			Style(
				style.Width(style.Fill),
				style.Align(style.Center),
				style.Gap(Space2),
				style.Padding(SpaceTight, Space2),
				style.Radius(RadiusMD),
				style.BorderWidth(1),
				transitionInteractiveColors().attr(),
				style.Dynamic(func() style.Attr {
					app.themeRev.Get()
					spec := app.currentTheme()
					return style.Of(
						style.Background(style.Palette.Surface),
						style.BorderColor(spec.Tokens.HairlineBorder),
						style.FocusWithin(style.BorderColor(style.Palette.Accent.Alpha(0.65))),
					)
				}),
			).
			Children(func() {
				ui.Icon(iconSearch).Style(
					style.Width(14),
					style.Height(14),
					style.NoShrink(true),
					style.TextColor(style.Palette.TextMuted),
					style.GroupFocusWithin(style.TextColor(style.Palette.Text)),
				)
				search := ui.TextInputBase(querySig).
					Placeholder(func() string {
						app.shellRev.Get()
						return app.msgs().ArchivedSessionsSearchPlaceholder()
					}).
					OnTextKey(func(k ui.TextKey) bool {
						if k.Key == ui.KeyEscape && k.Mods == 0 {
							app.closeArchivedModal()
							return true
						}
						return false
					}).
					Key("archived-search-input").
					Ref(&app.archivedSearchHandle).
					Label(func() string {
						app.shellRev.Get()
						return app.msgs().ArchivedSessionsSearchPlaceholder()
					}).
					Style(style.FontSize(12), style.Grow(1), style.MinWidth(0), style.Padding(SpaceHair, 0))
				if app.archivedFocusPending {
					app.archivedFocusPending = false
					search.AutoFocus()
				}
				search.OnChange(func() {
					app.notifyArchived()
				})

				ui.Show(func() bool {
					return strings.TrimSpace(querySig.Get()) != ""
				}, func() {
					clearBtn := ui.ButtonBase().Key("btn-archived-search-clear").
						Group().
						Label(func() string {
							app.shellRev.Get()
							return app.msgs().SidebarSearchClear()
						}).
						KeepFocus().
						Style(
							style.Width(18),
							style.Height(18),
							style.Radius(RadiusSM),
							style.Align(style.Center),
							style.Justify(style.Center),
							style.Cursor(style.CursorPointer),
							style.NoShrink(true),
							style.Hover(style.Background(style.Palette.SurfaceHover)),
						)
					clearBtn.Children(func() {
						ui.Text("✕").Style(
							style.FontSize(10),
							style.TextColor(style.Palette.TextMuted),
							style.GroupHover(style.TextColor(style.Palette.Text)),
						)
					})
					clearBtn.OnClick(func() {
						querySig.Set("")
						app.notifyArchived()
					})
				})
			})

		// 3. Scrollable list of archived sessions
		ui.ScrollView().Key("archived-modal-scroll").
			Style(style.Grow(1), style.Width(style.Fill)).
			Children(func() {
				ui.Column().Style(style.Width(style.Fill), style.Gap(SpaceTight)).Children(func() {
					ui.Dynamic(func() {
						app.archivedRev.Get()
						app.shellRev.Get()
						app.themeRev.Get()
						q := querySig.Get()
						spec := app.currentTheme()
						m := app.msgs()

						if app.archivedLoading && len(app.archivedThreads) == 0 {
							ui.Column().Key("archived-modal-loading").
								Style(style.Width(style.Fill), style.Align(style.Center), style.Justify(style.Center), style.Padding(Space6, Space4), style.Gap(Space2)).
								Children(func() {
									ui.Text(m.ArchivedSessionsLoading()).Style(
										style.FontSize(12),
										style.TextColor(style.Palette.TextMuted),
									)
								})
							return
						}

						filtered := filterArchivedThreads(app.archivedThreads, q)
						if len(filtered) == 0 {
							ui.Column().Key("archived-modal-empty").
								Style(style.Width(style.Fill), style.Align(style.Center), style.Justify(style.Center), style.Padding(Space6, Space4), style.Gap(Space2)).
								Children(func() {
									ui.Icon(iconArchive).Style(
										style.Width(22),
										style.Height(22),
										style.TextColor(style.Palette.TextMuted),
									)
									ui.Text(m.ArchivedSessionsEmptyTitle()).Style(
										style.FontSize(13),
										style.FontWeight(style.Bold),
										style.TextColor(style.Palette.Text),
									)
									ui.Text(m.ArchivedSessionsEmptyBody()).Style(
										style.FontSize(12),
										style.TextColor(style.Palette.TextMuted),
									)
								})
							return
						}

						for _, th := range filtered {
							th := th
							app.renderArchivedSessionRow(spec, th)
						}
					})
				})
			})
	})
}

func (app *App) renderArchivedSessionRow(spec ThemeSpec, th *threadItem) {
	m := app.msgs()
	projName := strings.TrimSpace(th.ProjectName)
	branch := th.SourceBranch()
	if branch == "" {
		branch = "main"
	}
	_, shortHarness := harnessMarkAndShortName(th.Harness)

	ui.Row().Key("archived-row-"+th.ID).
		Style(
			style.Width(style.Fill),
			style.Align(style.Center),
			style.Padding(Space2, SpaceSnug),
			style.Gap(Space2),
			style.Background(style.Palette.Surface),
			style.BorderWidth(1),
			style.BorderColor(spec.Tokens.HairlineBorder),
			style.Radius(RadiusLG),
			transitionInteractiveColors().attr(),
		).
		Children(func() {
			// Project badge
			if projName != "" {
				iconHash, iconB64 := app.resolveThreadProjectIcon(th)
				renderProjectBadge(spec, th.ProjectID, projName, iconHash, iconB64, 22, 22, 10, 1, 5)
			} else {
				ui.Box().Style(
					style.Width(22),
					style.Height(22),
					style.Radius(5),
					style.NoShrink(true),
					style.Align(style.Center),
					style.Justify(style.Center),
					style.Background(spec.Tokens.TrayBg),
				).Children(func() {
					ui.Icon(iconArchive).Style(
						style.Width(12),
						style.Height(12),
						style.TextColor(style.Palette.TextMuted),
					)
				})
			}

			// Title + Metadata
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
				ui.Text(th.Title).
					Style(
						style.FontSize(13),
						style.FontWeight(style.Bold),
						style.SingleLine(true),
						style.MinWidth(0),
						style.TextColor(style.Palette.Text),
					).
					TruncateMiddle()

				ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(SpaceTight)).Children(func() {
					if projName != "" {
						ui.Text(projName).
							Style(style.FontSize(11), style.SingleLine(true), style.TextColor(style.Palette.TextMuted))
						ui.Text("·").
							Style(style.FontSize(11), style.SingleLine(true), style.NoShrink(true), style.TextColor(style.Palette.TextMuted))
					}

					renderBrandLogo(protocol.ResolveHarnessBrand(th.Harness), 12).
						Label(shortHarness).
						Tooltip(shortHarness)
					if shortHarness != "" {
						ui.Text(shortHarness).
							Style(style.FontSize(11), style.SingleLine(true), style.NoShrink(true), style.TextColor(style.Palette.TextMuted))
					}

					ui.Text("·").
						Style(style.FontSize(11), style.SingleLine(true), style.NoShrink(true), style.TextColor(style.Palette.TextMuted))
					ui.Icon(worktreeIcon(th.IsMainWorktree)).Style(
						style.Width(11),
						style.Height(11),
						style.NoShrink(true),
						style.TextColor(style.Palette.TextMuted),
					)
					ui.Text(branch).
						Style(style.FontSize(11), style.SingleLine(true), style.MinWidth(0), style.TextColor(style.Palette.TextMuted)).
						TruncateMiddle()

					if strings.TrimSpace(th.Age) != "" {
						ui.Text("·").
							Style(style.FontSize(11), style.SingleLine(true), style.NoShrink(true), style.TextColor(style.Palette.TextMuted))
						ui.Text(th.Age).
							Style(style.FontSize(11), style.FontFeatures("tnum"), style.SingleLine(true), style.NoShrink(true), style.TextColor(style.Palette.TextMuted))
					}
				})
			})

			// Actions: Reactivate + Delete
			ui.Row().Style(style.Align(style.Center), style.Gap(Space1), style.NoShrink(true)).Children(func() {
				reactivateBtn := ui.ButtonBase().Key("btn-archived-reactivate-"+th.ID).
					Role(ui.RoleButton).
					Group().
					Label(m.SessionActionReactivate()).
					Tooltip(m.SessionActionReactivate()).
					KeepFocus().
					Style(
						style.Height(28),
						style.Padding(0, Space2),
						style.Gap(Space1),
						style.Radius(RadiusMD),
						style.Align(style.Center),
						style.Justify(style.Center),
						style.Cursor(style.CursorPointer),
						style.NoShrink(true),
						style.BorderWidth(1),
						style.BorderColor(style.Palette.Accent.Alpha(0.35)),
						style.Background(style.Palette.Accent.Alpha(0.14)),
						style.Hover(style.Background(style.Palette.Accent.Alpha(0.22))),
						style.Pressed(style.Background(style.Palette.Accent.Alpha(0.26))),
						transitionInteractiveColors().attr(),
					)
				reactivateBtn.Children(func() {
					ui.Icon(iconArchiveRestore).Style(
						style.Width(13),
						style.Height(13),
						style.NoShrink(true),
						style.TextColor(style.Palette.Accent),
					)
					ui.Text(m.SessionActionReactivate()).Style(
						style.FontSize(11.5),
						style.FontWeight(style.Medium),
						style.SingleLine(true),
						style.NoShrink(true),
						style.TextColor(style.Palette.Accent),
					)
				})
				reactivateBtn.OnClick(func() {
					app.archiveThread(th, false)
				})

				delBtn := ui.ButtonBase().Key("btn-archived-delete-"+th.ID).
					Role(ui.RoleButton).
					Group().
					Label(m.SessionActionDelete()).
					Tooltip(m.SessionActionDelete()).
					KeepFocus().
					Style(
						style.Width(28),
						style.Height(28),
						style.Radius(RadiusMD),
						style.Align(style.Center),
						style.Justify(style.Center),
						style.Cursor(style.CursorPointer),
						style.NoShrink(true),
						transitionInteractiveColors().attr(),
						style.Hover(style.Background(spec.Tokens.StatusFailed.Alpha(0.14))),
						style.Pressed(style.Background(spec.Tokens.StatusFailed.Alpha(0.22))),
					)
				delBtn.Children(func() {
					ui.Icon(iconTrash2).Style(
						style.Width(14),
						style.Height(14),
						style.TextColor(style.Palette.TextMuted),
						style.GroupHover(style.TextColor(spec.Tokens.StatusFailed)),
					)
				})
				delBtn.OnClick(func() {
					app.requestDeleteThread(th)
				})
			})
		})
}
