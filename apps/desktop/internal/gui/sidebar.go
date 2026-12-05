package gui

import (
	"fmt"
	"runtime"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
)

func (app *App) renderSidebar(c *ui.Context, spec ThemeSpec) {
	t := c.Theme()
	m := app.msgs()
	reg := app.vim.Registry()
	winW, _ := c.Size()
	effSide := app.effectiveSidebarWidth(winW)
	compactHeader := effSide > 0 && effSide < 220
	sidebarFocused := app.vim.Mode() == vim.ModeNormal && app.vim.Context() == vim.CtxSidebar

	col := ui.Column(c.Key("sidebar")).
		Fill().
		Transition(transitionInteractiveColors())
	col = animatePanelSlideEnter(c, app.hasRenderedFrame, col, -10, 0)
	if app.insetCards {
		borderCol := spec.Tokens.HairlineBorder
		if sidebarFocused {
			borderCol = spec.Tokens.ActiveBorder
		}
		col.Background(spec.Tokens.CardBg).
			Radius(RadiusCard).
			Clip().
			Border(BorderEmphasisWidth(spec.Dark, sidebarFocused), borderCol)
	} else {
		col.Background(spec.SidebarBg).
			BorderWidth(0, 1, 0, 0).
			BorderColor(spec.Tokens.HairlineBorder)
	}

	col.Children(func() {
		// Top Brand + Collapse Bar (44px) with active context indicator
		headerBorderW := float32(1)
		headerBorderCol := spec.Tokens.HairlineBorder
		if sidebarFocused && !app.insetCards {
			headerBorderW = BorderEmphasisWidth(spec.Dark, true)
			headerBorderCol = spec.Tokens.ActiveBorder
		}
		headerPadH := Space3
		headerGap := Space2
		collapsePadH := Space2
		openProjPadH := float32(7)
		if compactHeader {
			headerPadH = Space2
			headerGap = Space1
			collapsePadH = SpaceTight
			openProjPadH = SpaceTight
		}
		ui.Row(c).
			Height(44).
			FillWidth().
			Padding(0, headerPadH).
			Gap(headerGap).
			AlignItems(ui.Center).
			BorderWidth(0, 0, headerBorderW, 0).
			BorderColor(headerBorderCol).
			Children(func() {
				ui.Text(c, "sk").
					FontSize(12).
					Bold().
					TextColor(t.AccentText).
					Background(t.Accent).
					Padding(3, SpaceTight).
					Radius(NestedRadius(RadiusCard, Space2))
				ui.Text(c, "skein").FontSize(14).Bold().SingleLine()
				ui.Spacer(c)
				if ui.Button(c.Key("btn-sidebar-open-project"), "+").
					Label(m.SidebarOpenProject()).
					KeepFocus().
					Padding(3, openProjPadH).
					Clicked() {
					_ = reg.Execute(actionProjectOpenModal, nil)
				}
				if len(app.projects) > 0 {
					pickerKeyHint := "Ctrl+P"
					if runtime.GOOS == "darwin" {
						pickerKeyHint = "⌘P"
					}
					if compactHeader {
						pickerKeyHint = "⌕"
					}
					if ui.Button(c.Key("btn-open-picker"), pickerKeyHint).
						Label(m.SidebarPickerButton()).
						KeepFocus().
						Padding(3, SpaceTight).
						Clicked() {
						_ = reg.Execute(vim.ActionPickerOpen, nil)
					}
				}
				if ui.Button(c.Key("btn-collapse-sidebar"), "◧").
					Label(m.HeaderToggleSidebar()).
					KeepFocus().
					Padding(Space1, collapsePadH).
					Clicked() {
					_ = reg.Execute(vim.ActionToggleSidebar, nil)
				}
			})

		// Search Threads & Files + Concentric Attention/Projects Switcher (when projects exist)
		if len(app.projects) > 0 {
			ui.Column(c).FillWidth().Padding(SpaceSnug, SpaceSnug, SpaceTight, SpaceSnug).Gap(SpaceTight).Children(func() {
				search := ui.TextInput(c.Key("sidebar-search"), &app.sidebarQuery).
					Bind(&app.searchHandle).
					Placeholder(m.SidebarSearchPlaceholder()).
					Label(m.SidebarSearchPlaceholder()).
					FillWidth().
					OnTextKey(func(k ui.TextKey) bool {
						if k.Key == ui.KeyEscape && k.Mods == 0 {
							app.returnToNormalFocus(vim.CtxSidebar)
							return true
						}
						if k.Key == ui.KeyEnter && k.Mods == 0 {
							app.sidebarQuery = k.Text()
							app.rebuildFlatThreads()
							if len(app.flatThreads) > 0 {
								if th := app.activeThread(); th != nil {
									app.selectActiveThread(th)
								} else {
									app.selectActiveThread(app.flatThreads[0])
								}
							}
							app.returnToNormalFocus(vim.CtxSidebar)
							return true
						}
						if k.Key == ui.KeyDown && k.Mods == 0 {
							if len(app.flatThreads) > 0 {
								app.activeIdx = (app.activeIdx + 1) % len(app.flatThreads)
								app.selectActiveThread(app.flatThreads[app.activeIdx])
							}
							return true
						}
						if k.Key == ui.KeyUp && k.Mods == 0 {
							if len(app.flatThreads) > 0 {
								app.activeIdx = (app.activeIdx - 1 + len(app.flatThreads)) % len(app.flatThreads)
								app.selectActiveThread(app.flatThreads[app.activeIdx])
							}
							return true
						}
						return false
					})
				searchFocused := app.searchHandle.Focused(c)
				if search.PressedInside() || (searchFocused && !app.searchWasFocused) {
					app.vim.SetMode(vim.ModePicker)
					app.vim.SetContext(vim.CtxSidebar)
				}
				app.searchWasFocused = searchFocused
				if search.Changed() {
					app.rebuildFlatThreads()
				}

				// Concentric Attention | Projects segmented switcher
				segRadius := NestedRadius(RadiusLG, SpaceHair)
				ui.Row(c.Key("sidebar-view-switcher")).
					Role(ui.RoleRadioGroup).
					FillWidth().
					Padding(SpaceHair).
					Gap(SpaceHair).
					Background(spec.Tokens.TrayBg).
					Border(1, spec.Tokens.HairlineBorder).
					Radius(RadiusLG).
					Children(func() {
						attActive := app.sidebarView == "attention"
						attBtn := ui.Button(c.Key("btn-sidebar-view-attention"), m.SidebarViewAttention()).
							Role(ui.RoleRadio).
							Checked(attActive).
							KeepFocus().
							Grow(1).
							Padding(Space1, Space2).
							Radius(segRadius).
							Transition(transitionInteractiveColors())
						if attActive {
							attBtn.Background(spec.Tokens.CardBg).Border(1, spec.Tokens.HairlineBorder).TextColor(t.Text)
						} else {
							attBtn.TextColor(t.TextMuted)
						}
						if attBtn.Clicked() && !attActive {
							_ = reg.Execute(vim.ActionSidebarViewAttention, nil)
						}

						projActive := app.sidebarView == "projects"
						projBtn := ui.Button(c.Key("btn-sidebar-view-projects"), m.SidebarViewProjects()).
							Role(ui.RoleRadio).
							Checked(projActive).
							KeepFocus().
							Grow(1).
							Padding(Space1, Space2).
							Radius(segRadius).
							Transition(transitionInteractiveColors())
						if projActive {
							projBtn.Background(spec.Tokens.CardBg).Border(1, spec.Tokens.HairlineBorder).TextColor(t.Text)
						} else {
							projBtn.TextColor(t.TextMuted)
						}
						if projBtn.Clicked() && !projActive {
							_ = reg.Execute(vim.ActionSidebarViewProjects, nil)
						}
					})

				// Compact "Next Needs You" attention jump pill when any thread needs action
				needsYouCount := app.countNeedsAttentionThreads()
				if needsYouCount > 0 {
					jumpText := fmt.Sprintf("▸ %s (%d)", m.SidebarJumpNeedsYou(), needsYouCount)
					jumpBtn := ui.Button(c.Key("btn-sidebar-next-needs-you"), "").
						Label(m.SidebarJumpNeedsYou()).
						KeepFocus().
						FillWidth().
						Padding(Space1, Space2).
						Radius(RadiusMD).
						TextColor(spec.Tokens.StatusApproval).
						Background(spec.Tokens.StatusApproval.Alpha(0.14)).
						Border(1, spec.Tokens.StatusApproval.Alpha(0.35)).
						Transition(transitionInlineTray())
					jumpBtn.Children(func() {
						ui.Text(c.Key("sidebar-next-needs-you-text"), jumpText).
							SingleLine().
							TextColor(spec.Tokens.StatusApproval).
							ContentTransition(contentTransitionNumeric())
					})
					if jumpBtn.Clicked() {
						_ = reg.Execute(vim.ActionJumpNextNeedsYou, nil)
					}
				}
			})
		}

		// Scrollable Attention Triage or Project -> Threads hierarchy
		ui.Scroll(c.Key("sidebar-scroll")).Grow(1).FillWidth().Padding(SpaceTight, Space2).Children(func() {
			if len(app.projects) == 0 {
				ui.Column(c).FillWidth().Center().Padding(Space5, SpaceSnug).Gap(SpaceSnug).Children(func() {
					ui.Text(c, m.EmptyLandingTitle()).
						FontSize(12).
						TextColor(t.TextMuted)
					if ui.Button(c.Key("btn-sidebar-empty-open"), "+ "+m.EmptyLandingOpenBtn()).
						KeepFocus().
						Padding(5, SpaceSnug).
						Clicked() {
						app.openProjectModal(false)
					}
				})
				return
			}
			hasQuery := strings.TrimSpace(app.sidebarQuery) != ""
			if hasQuery && len(app.flatThreads) == 0 {
				ui.Column(c).FillWidth().Center().Padding(20, Space2).Children(func() {
					ui.Text(c, m.SidebarSearchEmpty(app.sidebarQuery)).
						FontSize(12).
						TextColor(t.TextMuted)
				})
				return
			}
			if app.sidebarView == "attention" {
				ui.Column(c.Key("sidebar-view-attention")).
					FillWidth().
					Transition(transitionViewCrossfade()).
					Children(func() {
						app.renderAttentionSidebar(c, spec, hasQuery)
					})
				return
			}
			ui.Column(c.Key("sidebar-view-projects")).
				FillWidth().
				Gap(Space3).
				Transition(transitionViewCrossfade()).
				Children(func() {
					for pIdx, pg := range app.projects {
						pIdx, pg := pIdx, pg
						app.renderProjectGroup(c, spec, pIdx, pg)
					}
				})
		})

		// Bottom-left Settings Entry (sole persistent chrome entry)
		ui.Column(c).
			FillWidth().
			Padding(Space2, SpaceSnug).
			BorderWidth(1, 0, 0, 0).
			BorderColor(spec.Tokens.HairlineBorder).
			Children(func() {
				settingsKeyHint := "Ctrl+,"
				if runtime.GOOS == "darwin" {
					settingsKeyHint = "⌘,"
				}
				settingsRow := ui.Row(c.Key("btn-sidebar-settings")).
					Role(ui.RoleButton).
					Label(m.SidebarSettings()).
					Focusable().
					TabStop(false).
					Height(36).
					FillWidth().
					AlignItems(ui.Center).
					Gap(Space2).
					Padding(SpaceTight, SpaceSnug).
					Radius(RadiusLG).
					Cursor(ui.CursorPointer).
					Transition(transitionInteractiveColors())
				hovered := settingsRow.Hovered()
				if hovered {
					settingsRow.Background(t.SurfaceHover)
				}
				if settingsRow.Clicked() {
					_ = reg.Execute(actionSettingsOpen, nil)
				}
				settingsRow.Children(func() {
					txtCol := t.TextMuted
					if hovered {
						txtCol = t.Text
					}
					ui.Text(c, "⚙").FontSize(13).TextColor(txtCol)
					ui.Text(c, m.SidebarSettings()).
						FontSize(13).
						SingleLine().
						TruncateMiddle().
						MinWidth(0).
						TextColor(txtCol).
						Grow(1)
					if len(app.diagnostics) > 0 {
						ui.Box(c).Size(6, 6).Radius(RadiusPill).Background(spec.Tokens.StatusApproval)
					}
					ui.Text(c, settingsKeyHint).
						FontSize(11).
						TextColor(t.TextMuted)
				})
			})
	})
}

func (app *App) countNeedsAttentionThreads() int {
	count := 0
	for _, th := range app.flatThreads {
		if th.NeedsAttention() {
			count++
		}
	}
	return count
}

func (app *App) renderAttentionSidebar(c *ui.Context, spec ThemeSpec, hasQuery bool) {
	ui.Column(c.Key("sidebar-attention-root")).FillWidth().Gap(Space3).Children(func() {
		if len(app.flatThreads) > 0 {
			app.renderAttentionBuckets(c, spec)
		}
		if !hasQuery && len(app.projects) > 0 {
			app.renderSidebarProjectsOverview(c, spec, len(app.flatThreads) == 0)
		}
	})
}

func (app *App) renderSidebarProjectsOverview(c *ui.Context, spec ThemeSpec, expanded bool) {
	t := c.Theme()
	m := app.msgs()
	activeTh := app.activeThread()
	activeProjIdx := app.activeProjectIndex()
	narrow := app.sidebarWidth > 0 && app.sidebarWidth < 224

	ui.Column(c.Key("sidebar-projects-overview")).FillWidth().Gap(Space2).Children(func() {
		headerCol := t.TextMuted
		dotCol := spec.Tokens.StatusMuted
		if expanded {
			dotCol = t.Accent
			headerCol = t.Text
		}
		ui.Row(c).FillWidth().Padding(SpaceHair, SpaceTight).AlignItems(ui.Center).Gap(SpaceTight).Children(func() {
			ui.Box(c).Size(6, 6).Radius(RadiusPill).Background(dotCol)
			ui.Text(c, m.SidebarProjectsSection(len(app.projects))).
				FontSize(11).
				Bold().
				SingleLine().
				TruncateMiddle().
				MinWidth(0).
				TextColor(headerCol).
				Grow(1)
		})

		for pIdx, pg := range app.projects {
			pIdx, pg := pIdx, pg
			isSelectedProj := pIdx == activeProjIdx && (activeTh == nil || activeTh.ProjectID == pg.ID)
			capsule := compactHostCapsuleForSidebar(pg.HostCapsule, app.sidebarWidth)
			defaultBr := strings.TrimSpace(pg.DefaultBranch)
			if defaultBr == "" {
				defaultBr = "main"
			}

			if expanded {
				card := ui.Column(c.Key("sidebar-proj-card-" + pg.ID)).
					Role(ui.RoleButton).
					Label(pg.Name).
					Focusable().
					TabStop(false).
					FillWidth().
					Padding(Space2, SpaceSnug).
					Gap(SpaceTight).
					Radius(NestedRadius(RadiusCard, Space2)).
					Cursor(ui.CursorPointer).
					Transition(transitionInteractiveColors())
				if isSelectedProj {
					card.Background(t.SurfaceHover).Border(1, t.Accent)
				} else if card.Hovered() {
					card.Background(spec.Tokens.TrayBg).Border(1, spec.Tokens.HairlineBorder)
				} else {
					card.Background(t.Surface).Border(1, spec.Tokens.HairlineBorder)
				}
				if card.Clicked() {
					app.selectProject(pIdx)
					app.returnToNormalFocus(vim.CtxSidebar)
				}
				card.Children(func() {
					// Line 1: Project Name + Host Capsule
					ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(SpaceTight).Children(func() {
						ui.Text(c, pg.Name).
							FontSize(13).
							Bold().
							SingleLine().
							TruncateMiddle().
							MinWidth(0).
							TextColor(t.Text).
							Grow(1)
						if capsule != "" {
							ui.Text(c, "["+capsule+"]").
								FontSize(10).
								SingleLine().
								MaxWidth(76).
								TruncateMiddle().
								Tooltip(pg.HostCapsule).
								TextColor(t.TextMuted).
								Background(spec.Tokens.TrayBg).
								Padding(1, 5).
								Radius(RadiusSM)
						}
					})

					// Line 2: Default branch + worktree count
					ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(SpaceTight).Children(func() {
						ui.Text(c, "⎇ "+defaultBr).
							FontSize(11).
							SingleLine().
							TruncateMiddle().
							MinWidth(0).
							TextColor(t.Accent).
							Grow(1)
						if len(pg.Worktrees) > 0 {
							wtBadge := fmt.Sprintf("⊞ %d", len(pg.Worktrees))
							if !narrow {
								wtBadge = m.SidebarProjectWorktrees(len(pg.Worktrees))
							}
							ui.Text(c, wtBadge).
								FontSize(10).
								SingleLine().
								Shrink(0).
								Tooltip(m.SidebarProjectWorktrees(len(pg.Worktrees))).
								TextColor(t.TextMuted).
								Background(spec.Tokens.TrayBg).
								Padding(1, 5).
								Radius(RadiusSM)
						}
					})

					// Line 3: Repository root path
					if strings.TrimSpace(pg.RootPath) != "" {
						ui.Text(c, pg.RootPath).
							FontSize(11).
							SingleLine().
							TruncateMiddle().
							MinWidth(0).
							Tooltip(pg.RootPath).
							TextColor(t.TextMuted)
					}

					// Line 4: Empty-thread status + direct "+ New thread" CTA
					ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(SpaceTight).Children(func() {
						statusTxt := m.SidebarProjectEmptyThreads()
						if len(pg.Threads) > 0 {
							statusTxt = m.SettingsProjectThreadCount(len(pg.Threads))
						}
						ui.Text(c, statusTxt).
							FontSize(11).
							SingleLine().
							TruncateMiddle().
							MinWidth(0).
							TextColor(t.TextMuted).
							Grow(1)
						newBtnLbl := "+ " + m.SidebarNewThread()
						if narrow {
							newBtnLbl = "+"
						}
						if ui.Button(c.Key("btn-card-new-thread-"+pg.ID), newBtnLbl).
							Label(m.SidebarNewThread()).
							KeepFocus().
							Disabled(app.sessionCreateInFlight).
							Shrink(0).
							Padding(2, Space2).
							Radius(RadiusSM).
							Clicked() && !app.sessionCreateInFlight {
							app.createNewThread(pIdx)
						}
					})
				})
				continue
			}

			// Compact project summary row below Attention buckets
			ui.Row(c.Key("sidebar-proj-summary-wrap-"+pg.ID)).FillWidth().AlignItems(ui.Center).Gap(Space1).Children(func() {
				row := ui.Column(c.Key("sidebar-proj-summary-" + pg.ID)).
					Role(ui.RoleButton).
					Label(pg.Name).
					Focusable().
					TabStop(false).
					Grow(1).
					MinWidth(0).
					Padding(Space1, Space2).
					Gap(2).
					Radius(NestedRadius(RadiusCard, Space2)).
					Cursor(ui.CursorPointer).
					Transition(transitionInteractiveColors())
				if activeTh == nil && pIdx == activeProjIdx {
					row.Background(t.SurfaceHover).Border(1, t.Accent)
				} else if row.Hovered() {
					row.Background(spec.Tokens.TrayBg)
				}
				if row.Clicked() {
					app.selectProject(pIdx)
					app.returnToNormalFocus(vim.CtxSidebar)
				}
				row.Children(func() {
					ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(SpaceTight).Children(func() {
						ui.Text(c, pg.Name).
							FontSize(12).
							Bold().
							SingleLine().
							TruncateMiddle().
							MinWidth(0).
							TextColor(t.Text).
							Grow(1)
						if capsule != "" {
							ui.Text(c, "["+capsule+"]").
								FontSize(10).
								SingleLine().
								MaxWidth(72).
								TruncateMiddle().
								Tooltip(pg.HostCapsule).
								TextColor(t.TextMuted).
								Background(spec.Tokens.TrayBg).
								Padding(1, 4).
								Radius(RadiusSM)
						}
					})
					metaText := fmt.Sprintf("⎇ %s · %s", defaultBr, m.SettingsProjectThreadCount(len(pg.Threads)))
					if len(pg.Threads) == 0 {
						metaText = fmt.Sprintf("⎇ %s · %s", defaultBr, m.SidebarProjectEmptyThreads())
					}
					ui.Text(c, metaText).
						FontSize(10).
						SingleLine().
						TruncateMiddle().
						MinWidth(0).
						Tooltip(pg.RootPath).
						TextColor(t.TextMuted)
				})
				if ui.Button(c.Key("btn-att-new-thread-"+pg.ID), "+").
					Label(m.SidebarNewThread()).
					KeepFocus().
					Disabled(app.sessionCreateInFlight).
					Shrink(0).
					Padding(1, SpaceTight).
					Clicked() && !app.sessionCreateInFlight {
					app.createNewThread(pIdx)
				}
			})
		}

		if expanded {
			ui.Text(c, m.SidebarProjectReadyHint()).
				FontSize(11).
				Padding(Space1, SpaceTight).
				TextColor(t.TextMuted)
		}
	})
}

func compactHostCapsuleForSidebar(capsule string, sidebarW float32) string {
	if sidebarW > 0 && sidebarW < 220 {
		if idx := strings.Index(capsule, "·"); idx > 0 {
			return capsule[:idx]
		}
	}
	return capsule
}

func (app *App) renderAttentionBuckets(c *ui.Context, spec ThemeSpec) {
	m := app.msgs()
	active := app.activeThread()

	var needsYou, working, ready []*threadItem
	for _, th := range app.flatThreads {
		switch {
		case th.NeedsAttention():
			needsYou = append(needsYou, th)
		case app.isThreadRunning(th):
			working = append(working, th)
		default:
			ready = append(ready, th)
		}
	}

	ui.Column(c.Key("sidebar-attention-buckets")).FillWidth().Gap(Space3).Children(func() {
		if len(needsYou) > 0 {
			bucketCol := spec.Tokens.StatusApproval
			for _, th := range needsYou {
				if th.Status == protocol.SessionError && th.PendingApproval == nil {
					bucketCol = spec.Tokens.StatusFailed
					break
				}
			}
			app.renderAttentionBucket(c, spec, "needs-you", m.SidebarBucketNeedsYou(len(needsYou)), bucketCol, needsYou, active)
		}
		if len(working) > 0 {
			app.renderAttentionBucket(c, spec, "working", m.SidebarBucketWorking(len(working)), spec.Tokens.StatusWorking, working, active)
		}
		if len(ready) > 0 {
			app.renderAttentionBucket(c, spec, "ready", m.SidebarBucketReady(len(ready)), spec.Tokens.StatusMuted, ready, active)
		}
	})
}

func (app *App) renderAttentionBucket(
	c *ui.Context,
	spec ThemeSpec,
	bucketID string,
	title string,
	headerCol ui.Color,
	threads []*threadItem,
	active *threadItem,
) {
	ui.Column(c.Key("bucket-"+bucketID)).FillWidth().Gap(Space1).Children(func() {
		ui.Row(c).FillWidth().Padding(SpaceHair, SpaceTight).AlignItems(ui.Center).Gap(SpaceTight).Children(func() {
			ui.Box(c).Size(6, 6).Radius(RadiusPill).Background(headerCol)
			ui.Text(c, title).
				FontSize(11).
				Bold().
				SingleLine().
				TextColor(headerCol).
				Grow(1)
		})
		for _, th := range threads {
			th := th
			app.renderSidebarThreadRow(c, spec, th, active)
		}
	})
}

func (app *App) renderProjectGroup(c *ui.Context, spec ThemeSpec, projIdx int, pg *projectGroup) {
	t := c.Theme()
	m := app.msgs()
	active := app.activeThread()
	hasQuery := strings.TrimSpace(app.sidebarQuery) != ""

	if hasQuery {
		matched := false
		for _, th := range pg.Threads {
			if app.indexOfThread(th.ID) >= 0 {
				matched = true
				break
			}
		}
		if !matched {
			return
		}
	}

	collapsed := app.collapsedProjects[pg.ID]
	foldGlyph := "▾ "
	if collapsed {
		foldGlyph = "▸ "
	}

	ui.Column(c.Key("proj-" + pg.ID)).FillWidth().Gap(Space1).Children(func() {
		// Project Header + Host Capsule + New Thread (+)
		capsule := compactHostCapsuleForSidebar(pg.HostCapsule, app.sidebarWidth)
		isSelectedProj := active == nil && projIdx == app.activeProjectIndex()
		ui.Row(c).FillWidth().Padding(SpaceHair, SpaceTight).AlignItems(ui.Center).Gap(SpaceTight).Children(func() {
			hdrRow := ui.Row(c.Key("proj-toggle-" + pg.ID)).
				Role(ui.RoleButton).
				Label(pg.Name).
				Focusable().
				TabStop(false).
				Grow(1).
				MinWidth(0).
				Padding(2, 4).
				Gap(SpaceTight).
				Radius(RadiusSM).
				AlignItems(ui.Center).
				Cursor(ui.CursorPointer).
				Transition(transitionInteractiveColors())
			if isSelectedProj {
				hdrRow.Background(t.SurfaceHover).Border(1, t.Accent)
			} else if hdrRow.Hovered() {
				hdrRow.Background(spec.Tokens.TrayBg)
			}
			if hdrRow.Clicked() {
				if app.collapsedProjects == nil {
					app.collapsedProjects = make(map[string]bool)
				}
				app.selectedProjIdx = projIdx
				app.selectedProjectID = pg.ID
				app.collapsedProjects[pg.ID] = !app.collapsedProjects[pg.ID]
				app.rebuildFlatThreads()
				app.returnToNormalFocus(vim.CtxSidebar)
			}
			hdrRow.Children(func() {
				hdrTextCol := t.TextMuted
				if isSelectedProj {
					hdrTextCol = t.Text
				}
				ui.Text(c, foldGlyph+pg.Name).
					FontSize(12).
					Bold().
					SingleLine().
					TruncateMiddle().
					MinWidth(0).
					TextColor(hdrTextCol).
					Grow(1)
				ui.Text(c, "["+capsule+"]").
					FontSize(11).
					SingleLine().
					MaxWidth(96).
					TruncateMiddle().
					Tooltip(pg.HostCapsule).
					TextColor(t.TextMuted).
					Background(spec.Tokens.TrayBg).
					Padding(1, 5).
					Radius(RadiusSM)
			})
			if ui.Button(c.Key("new-thread-"+pg.ID), "+").
				Label(m.SidebarNewThread()).
				KeepFocus().
				Disabled(app.sessionCreateInFlight).
				Padding(1, SpaceTight).
				Clicked() && !app.sessionCreateInFlight {
				if app.collapsedProjects != nil {
					app.collapsedProjects[pg.ID] = false
				}
				app.createNewThread(projIdx)
			}
		})

		if collapsed && app.sidebarQuery == "" {
			return
		}

		// Threads inside Project (ordered parent-before-child by rebuildFlatThreads;
		// ↳ child indentation is strictly limited to Projects view).
		defaultBr := strings.TrimSpace(pg.DefaultBranch)
		if defaultBr == "" {
			defaultBr = "main"
		}
		ui.Column(c.Key("proj-threads-" + pg.ID)).
			FillWidth().
			Gap(Space1).
			Transition(transitionDisclosureBody()).
			Children(func() {
				if !hasQuery {
					ui.Row(c.Key("proj-meta-"+pg.ID)).FillWidth().Padding(0, Space2, SpaceHair, Space2).Gap(SpaceTight).AlignItems(ui.Center).Children(func() {
						ui.Text(c, "⎇ "+defaultBr).
							FontSize(10).
							SingleLine().
							Shrink(0).
							TextColor(t.Accent)
						if len(pg.Worktrees) > 0 {
							ui.Text(c, fmt.Sprintf("⊞ %d", len(pg.Worktrees))).
								FontSize(10).
								SingleLine().
								Shrink(0).
								Tooltip(m.SidebarProjectWorktrees(len(pg.Worktrees))).
								TextColor(t.TextMuted)
						}
						if strings.TrimSpace(pg.RootPath) != "" {
							ui.Text(c, pg.RootPath).
								FontSize(10).
								SingleLine().
								TruncateMiddle().
								MinWidth(0).
								Tooltip(pg.RootPath).
								TextColor(t.TextMuted).
								Grow(1)
						}
					})
				}
				visibleThreads := make([]*threadItem, 0, len(pg.Threads))
				for _, th := range pg.Threads {
					if app.indexOfThread(th.ID) >= 0 {
						visibleThreads = append(visibleThreads, th)
					}
				}
				if len(visibleThreads) == 0 && !hasQuery {
					emptyCard := ui.Row(c.Key("proj-empty-" + pg.ID)).
						Role(ui.RoleButton).
						Label(pg.Name + " · " + m.SidebarProjectEmptyThreads()).
						Focusable().
						TabStop(false).
						FillWidth().
						Padding(SpaceTight, Space2).
						Gap(SpaceTight).
						AlignItems(ui.Center).
						Radius(NestedRadius(RadiusCard, Space2)).
						Cursor(ui.CursorPointer).
						Transition(transitionInteractiveColors())
					if isSelectedProj {
						emptyCard.Background(t.SurfaceHover).Border(1, spec.Tokens.HairlineBorder)
					} else if emptyCard.Hovered() {
						emptyCard.Background(spec.Tokens.TrayBg)
					} else {
						emptyCard.Background(t.Surface).Border(1, spec.Tokens.HairlineBorder)
					}
					if emptyCard.Clicked() {
						app.selectProject(projIdx)
						app.returnToNormalFocus(vim.CtxSidebar)
					}
					emptyCard.Children(func() {
						ui.Text(c, m.SidebarProjectEmptyThreads()).
							FontSize(11).
							SingleLine().
							TruncateMiddle().
							MinWidth(0).
							TextColor(t.TextMuted).
							Grow(1)
						if ui.Button(c.Key("btn-empty-proj-new-thread-"+pg.ID), "+ "+m.SidebarNewThread()).
							Label(m.SidebarNewThread()).
							KeepFocus().
							Disabled(app.sessionCreateInFlight).
							Shrink(0).
							Padding(2, SpaceTight).
							Radius(RadiusSM).
							Clicked() && !app.sessionCreateInFlight {
							app.createNewThread(projIdx)
						}
					})
					return
				}
				seenVisible := make(map[string]bool, len(visibleThreads))
				narrowSidebar := app.sidebarWidth > 0 && app.sidebarWidth < 236
				for _, th := range visibleThreads {
					th := th
					isSelected := active != nil && active.ID == th.ID
					showIndent := th.ParentSessionID != "" && seenVisible[th.ParentSessionID]
					isOrphanChild := th.ParentSessionID != "" && !showIndent
					seenVisible[th.ID] = true

					leftPad := float32(8)
					if showIndent {
						depth := threadLineageDepth(pg, th)
						leftPad = float32(8 + min(max(depth, 1), 2)*8)
					}
					moveDiffToSecondLine := (th.Additions > 0 || th.Deletions > 0) && (narrowSidebar || showIndent)

					row := ui.Column(c.Key("thread-" + th.ID)).
						Role(ui.RoleButton).
						Label(th.Title).
						Focusable().
						TabStop(false).
						FillWidth().
						Padding(5, 8, 5, leftPad).
						Gap(3).
						Radius(NestedRadius(RadiusCard, Space2)).
						Cursor(ui.CursorPointer).
						Transition(transitionInteractiveColors())

					if isSelected {
						sidebarFocused := app.vim.Mode() == vim.ModeNormal && app.vim.Context() == vim.CtxSidebar
						if sidebarFocused {
							row.Background(t.SurfaceHover).Border(1, t.Accent)
						} else {
							row.Background(t.SurfaceHover).Border(1, spec.Tokens.HairlineBorder)
						}
					} else if row.Hovered() {
						row.Background(spec.Tokens.TrayBg)
					}
					if row.Clicked() {
						app.returnToNormalFocus(vim.CtxSidebar)
						app.selectedProjIdx = projIdx
						app.selectActiveThread(th)
					}

					row.Children(func() {
						ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
							if showIndent {
								ui.Box(c).Width(12).Shrink(0).AlignItems(ui.Center).Children(func() {
									ui.Text(c, "↳").FontSize(11).TextColor(t.TextMuted)
								})
							}
							dot, dotColor := threadStatusGlyph(spec, th)
							ui.Text(c, dot).FontSize(12).Bold().Shrink(0).TextColor(dotColor)
							if app.isFlashActive() && app.vim.FlashQuery() != "" {
								ui.Box(c).Grow(1).MinWidth(0).Children(func() {
									app.renderFlashTextLine(c, spec, "thread:"+th.ID, th.Title, 13, t.Text, false)
								})
							} else {
								ui.Text(c, th.Title).
									FontSize(13).
									SingleLine().
									TruncateMiddle().
									MinWidth(0).
									Grow(1)
							}
							if !moveDiffToSecondLine {
								if th.Additions > 0 {
									ui.Text(c, fmt.Sprintf("+%d", th.Additions)).
										FontSize(11).
										Shrink(0).
										TextColor(spec.BadgeAddition)
								}
								if th.Deletions > 0 {
									ui.Text(c, fmt.Sprintf("-%d", th.Deletions)).
										FontSize(11).
										Shrink(0).
										TextColor(spec.BadgeDeletion)
								}
							}
							ui.Text(c, th.Age).FontSize(11).Shrink(0).TextColor(t.TextMuted)
						})

						branch := th.SourceBranch()
						showBranch := branch != "" && !th.IsMainWorktree && branch != defaultBr
						if th.Harness != "" || showBranch || isOrphanChild || moveDiffToSecondLine {
							metaLeftPad := float32(16)
							if showIndent {
								metaLeftPad = 34
							}
							ui.Row(c).FillWidth().Padding(0, 0, 0, metaLeftPad).Gap(5).AlignItems(ui.Center).Children(func() {
								if isOrphanChild {
									ui.Text(c, m.SidebarForkBadge()).
										FontSize(10).
										SingleLine().
										Shrink(0).
										TextColor(t.Accent).
										Background(t.Accent.Alpha(0.14)).
										Padding(1, 5).
										Radius(4)
								}
								if th.Harness != "" {
									ui.Text(c, string(th.Harness)).
										FontSize(10).
										SingleLine().
										Shrink(0).
										TextColor(t.TextMuted).
										Background(t.Surface).
										Padding(1, 5).
										Radius(4)
								}
								if showBranch {
									ui.Text(c, "⎇ "+branch).
										FontSize(10).
										SingleLine().
										TruncateMiddle().
										MinWidth(0).
										TextColor(t.Accent).
										Grow(1)
								}
								if moveDiffToSecondLine {
									if !showBranch {
										ui.Spacer(c)
									}
									if th.Additions > 0 {
										ui.Text(c, fmt.Sprintf("+%d", th.Additions)).
											FontSize(11).
											Shrink(0).
											TextColor(spec.BadgeAddition)
									}
									if th.Deletions > 0 {
										ui.Text(c, fmt.Sprintf("-%d", th.Deletions)).
											FontSize(11).
											Shrink(0).
											TextColor(spec.BadgeDeletion)
									}
								}
							})
						}
					})
				}
			})
	})
}

func (app *App) renderSidebarThreadRow(c *ui.Context, spec ThemeSpec, th *threadItem, active *threadItem) {
	t := c.Theme()
	isSelected := active != nil && active.ID == th.ID
	rowRadius := NestedRadius(RadiusCard, Space2)

	row := ui.Column(c.Key("thread-" + th.ID)).
		Role(ui.RoleButton).
		Label(th.Title).
		Focusable().
		TabStop(false).
		FillWidth().
		Padding(SpaceTight, Space2).
		Gap(SpaceHair).
		Radius(rowRadius).
		Cursor(ui.CursorPointer).
		Transition(transitionInteractiveColors())

	if isSelected {
		sidebarFocused := app.vim.Mode() == vim.ModeNormal && app.vim.Context() == vim.CtxSidebar
		if sidebarFocused {
			row.Background(t.SurfaceHover).Border(1, t.Accent)
		} else {
			row.Background(t.SurfaceHover).Border(1, spec.Tokens.HairlineBorder)
		}
	} else if row.Hovered() {
		row.Background(spec.Tokens.TrayBg)
	}
	if row.Clicked() {
		app.returnToNormalFocus(vim.CtxSidebar)
		for pi, pg := range app.projects {
			if pg.ID == th.ProjectID {
				app.selectedProjIdx = pi
				break
			}
		}
		app.selectActiveThread(th)
	}

	row.Children(func() {
		// Top line: Status Glyph + Project Monogram Badge + Fork Badge (Attention view) + Title + Diff Stats + Age
		ui.Row(c).FillWidth().Gap(SpaceTight).AlignItems(ui.Center).Children(func() {
			dot, dotColor := threadStatusGlyph(spec, th)
			ui.Text(c, dot).FontSize(12).Bold().TextColor(dotColor)

			ui.Text(c, th.ProjectMonogram()).
				FontSize(10).
				Bold().
				SingleLine().
				TextColor(t.TextMuted).
				Background(spec.Tokens.TrayBg).
				Border(1, spec.Tokens.HairlineBorder).
				Padding(1, 4).
				Radius(NestedRadius(RadiusMD, SpaceHair))

			if th.ParentSessionID != "" {
				ui.Text(c, app.msgs().SidebarForkBadge()).
					FontSize(10).
					SingleLine().
					Shrink(0).
					TextColor(t.Accent).
					Background(t.Accent.Alpha(0.14)).
					Padding(1, 5).
					Radius(4)
			}

			if app.isFlashActive() && app.vim.FlashQuery() != "" {
				ui.Box(c).Grow(1).MinWidth(0).Children(func() {
					app.renderFlashTextLine(c, spec, "thread:"+th.ID, th.Title, 13, t.Text, false)
				})
			} else {
				ui.Text(c, th.Title).
					FontSize(13).
					SingleLine().
					TruncateMiddle().
					MinWidth(0).
					Grow(1)
			}
			if th.Additions > 0 {
				ui.Text(c, fmt.Sprintf("+%d", th.Additions)).
					FontSize(11).
					TextColor(spec.BadgeAddition)
			}
			if th.Deletions > 0 {
				ui.Text(c, fmt.Sprintf("-%d", th.Deletions)).
					FontSize(11).
					TextColor(spec.BadgeDeletion)
			}
			ui.Text(c, th.Age).FontSize(11).TextColor(t.TextMuted)
		})

		// Second line: 1-line Contextual Blocking Subtitle
		subText, subColor := app.sidebarThreadSubtitle(spec, th)
		if subText != "" {
			ui.Text(c, subText).
				FontSize(11).
				SingleLine().
				TruncateMiddle().
				MinWidth(0).
				Padding(0, 0, 0, 18).
				TextColor(subColor)
		}
	})
}

func (app *App) sidebarThreadSubtitle(spec ThemeSpec, th *threadItem) (string, ui.Color) {
	if th == nil {
		return "", spec.UI.TextMuted
	}
	m := app.msgs()
	branch := th.SourceBranch()
	if branch == "" {
		branch = "main"
	}
	if th.PendingApproval != nil {
		cmd := strings.TrimSpace(th.PendingApproval.Command)
		if cmd == "" {
			cmd = strings.TrimSpace(th.PendingApproval.FilePath)
		}
		return m.SidebarSubtitleApproval(cmd), spec.Tokens.StatusApproval
	}
	if th.Status == protocol.SessionError {
		errSummary := m.SessionErrorTitle()
		if th.LastError != nil {
			rpcCopy := th.LastError.Error
			if localized := strings.TrimSpace(app.localizeRPCError(&rpcCopy)); localized != "" {
				errSummary = localized
			}
		}
		return m.SidebarSubtitleError(errSummary), spec.Tokens.StatusFailed
	}
	if app.isThreadRunning(th) {
		return m.SidebarSubtitleWorking(branch), spec.Tokens.StatusWorking
	}
	return m.SidebarSubtitleReady(th.ProjectName, branch), spec.UI.TextMuted
}

func (app *App) focusSidebarSearch() {
	app.dismissAllTransientOverlays(true)
	app.sidebarOpen = true
	app.searchWasFocused = false
	app.vim.SetMode(vim.ModePicker)
	app.vim.SetContext(vim.CtxSidebar)
	app.searchHandle.Focus()
}

func (app *App) startInlineThreadRename() {
	th := app.activeThread()
	if th == nil {
		return
	}
	app.dismissAllTransientOverlays(true)
	app.renameFocusPending = true
	app.titleEditActive = true
	app.titleEditOrig = th.Title
	app.vim.SetMode(vim.ModeInsert)
}

func (app *App) toggleActiveProjectFold() {
	if len(app.projects) == 0 {
		return
	}
	if app.sidebarView != "projects" {
		app.sidebarView = "projects"
	}
	if app.collapsedProjects == nil {
		app.collapsedProjects = make(map[string]bool)
	}
	idx := app.activeProjectIndex()
	if idx < 0 || idx >= len(app.projects) {
		idx = 0
	}
	pg := app.projects[idx]
	app.selectedProjIdx = idx
	app.collapsedProjects[pg.ID] = !app.collapsedProjects[pg.ID]
	app.rebuildFlatThreads()
}

func (app *App) activeProjectIndex() int {
	if len(app.projects) == 0 {
		return 0
	}
	if app.activeThreadID != "" {
		for i, pg := range app.projects {
			if !app.collapsedProjects[pg.ID] {
				continue
			}
			for _, item := range pg.Threads {
				if item.ID == app.activeThreadID {
					return i
				}
			}
		}
	}
	if th := app.activeThread(); th != nil {
		for i, pg := range app.projects {
			if pg.ID == th.ProjectID {
				return i
			}
			for _, item := range pg.Threads {
				if item.ID == th.ID {
					return i
				}
			}
		}
	}
	if app.selectedProjectID != "" {
		for i, pg := range app.projects {
			if pg.ID == app.selectedProjectID {
				return i
			}
		}
	}
	if app.selectedProjIdx >= 0 && app.selectedProjIdx < len(app.projects) {
		return app.selectedProjIdx
	}
	return 0
}

func (app *App) indexOfThread(id string) int {
	for i, th := range app.flatThreads {
		if th.ID == id {
			return i
		}
	}
	return -1
}

func threadStatusGlyph(spec ThemeSpec, th *threadItem) (string, ui.Color) {
	if th.Status == protocol.SessionError {
		return "✕", spec.Tokens.StatusFailed
	}
	if th.PendingApproval != nil || th.Status == protocol.SessionWaitingApproval {
		return "▸!", spec.Tokens.StatusApproval
	}
	if isThreadRunningItem(th) {
		return "●", spec.Tokens.StatusWorking
	}
	return "○", spec.Tokens.StatusMuted
}
