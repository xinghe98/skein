package gui

import (
	"fmt"
	"hash/fnv"
	"runtime"
	"strings"
	"unicode"

	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
)

func (app *App) renderSidebar(c *ui.Context, spec ThemeSpec) {
	t := c.Theme()
	m := app.msgs()
	reg := app.vim.Registry()
	winW, winH := c.Size()
	effSide := app.effectiveSidebarWidth(winW)
	compactHeader := effSide > 0 && effSide < 220
	sidebarFocused := app.vimEnabled && app.vim.Mode() == vim.ModeNormal && app.vim.Context() == vim.CtxSidebar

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

	// Persistent local UI state for bottom collapsible drawers (no App struct churn).
	workingExpanded := ui.Local(col, "sidebar-working-expanded", func() bool { return true })
	settledExpanded := ui.Local(col, "sidebar-settled-expanded", func() bool { return false })
	rowHover, _ := sidebarRowStateBg(spec, app.insetCards)

	col.Children(func() {
		// 1. Top Integrated Brand Header Bar (44px): Orca-style [traffic lights] skein [panel-left]
		tb := computeTitleBarClearance(c.TitleBar())
		shellPad := app.shellOuterInsets(tb)
		headerBorderW := float32(1)
		headerBorderCol := spec.Tokens.HairlineBorder
		if sidebarFocused && !app.insetCards {
			headerBorderW = BorderEmphasisWidth(spec.Dark, true)
			headerBorderCol = spec.Tokens.ActiveBorder
		}
		headerPadH := Space3
		headerGap := Space2
		if compactHeader {
			headerPadH = Space2
			headerGap = SpaceTight
		}
		padLeft := titleBarEdgePad(headerPadH, tb.Left, shellPad.Left)
		ui.Row(c.Key("sidebar-header")).
			Height(tb.Height).
			FillWidth().
			Padding(0, headerPadH, 0, padLeft).
			Gap(headerGap).
			AlignItems(ui.Center).
			BorderWidth(0, 0, headerBorderW, 0).
			BorderColor(headerBorderCol).
			DragWindow().
			Children(func() {
				ui.Text(c, "skein").
					FontSize(14).
					FontWeight(600).
					SingleLine().
					TruncateMiddle().
					MinWidth(0).
					TextColor(t.Text)

				collapseBtn := ui.ButtonBase(c.Key("btn-collapse-sidebar")).
					Label(m.HeaderToggleSidebar()).
					Tooltip(m.HeaderToggleSidebar()).
					KeepFocus().
					Shrink(0).
					Size(26, 26).
					Radius(RadiusMD).
					Cursor(ui.CursorPointer).
					Transition(transitionInteractiveColors())
				collapseIconCol := t.TextMuted
				if collapseBtn.Hovered() {
					collapseBtn.Background(rowHover)
					collapseIconCol = t.Text
				}
				collapseBtn.Children(func() {
					ui.Icon(c, iconPanelLeft).Size(16, 16).TextColor(collapseIconCol)
				})
				if collapseBtn.Clicked() {
					_ = reg.Execute(vim.ActionToggleSidebar, nil)
				}

				ui.Spacer(c)
				app.renderSidebarGroupMenuTriggerAndPopover(c, spec, rowHover, compactHeader)
			})

		// 2. Search + 3 compact action icons row: [search] Search   [list-filter] [folder-plus] [square-pen]
		searchRowPadH := SpaceSnug
		searchRowGap := Space1
		iconBtnSize := float32(26)
		if compactHeader {
			searchRowPadH = SpaceTight
			searchRowGap = SpaceHair
			iconBtnSize = 24
		}
		pickerShortcut := "Ctrl+P"
		openProjShortcut := "Ctrl+O"
		newThreadShortcut := "Ctrl+N"
		settingsKeyHint := "Ctrl+,"
		if runtime.GOOS == "darwin" {
			pickerShortcut = "⌘P"
			openProjShortcut = "⌘O"
			newThreadShortcut = "⌘N"
			settingsKeyHint = "⌘,"
		}

		ui.Row(c.Key("sidebar-search-row")).
			FillWidth().
			Padding(SpaceTight, searchRowPadH, SpaceTight, searchRowPadH).
			Gap(searchRowGap).
			AlignItems(ui.Center).
			Children(func() {
				searchFocused := app.searchHandle.Focused(c)
				searchBox := ui.Row(c.Key("sidebar-search-box")).
					Grow(1).
					MinWidth(0).
					AlignItems(ui.Center).
					Gap(Space1).
					Padding(SpaceHair, SpaceTight).
					Radius(RadiusMD).
					Transition(transitionInteractiveColors())
				if searchFocused {
					searchBox.Background(rowHover).
						Border(1, t.Accent.Alpha(0.65))
				} else if searchBox.Hovered() {
					searchBox.Background(rowHover).
						Border(1, spec.Transparent)
				} else {
					searchBox.Background(spec.Transparent).
						Border(1, spec.Transparent)
				}
				searchBox.Children(func() {
					iconCol := t.TextMuted
					if searchFocused {
						iconCol = t.Text
					}
					ui.Icon(c, iconSearch).Size(14, 14).Shrink(0).TextColor(iconCol)

					search := ui.TextInputBase(c.Key("sidebar-search"), &app.sidebarQuery).
						Bind(&app.searchHandle).
						Placeholder(m.SidebarSearchShort()).
						Label(m.SidebarSearchPlaceholder()).
						FontSize(12).
						Grow(1).
						MinWidth(0).
						Padding(Space1, 0).
						OnTextKey(func(k ui.TextKey) bool {
							if k.Key == ui.KeyEscape && k.Mods == 0 {
								if !app.vimEnabled && (strings.TrimSpace(app.sidebarQuery) != "" || strings.TrimSpace(k.Text()) != "") {
									app.sidebarQuery = ""
									k.SetText("")
									app.rebuildFlatThreads()
									return true
								}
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
					if search.PressedInside() || (searchFocused && !app.searchWasFocused) {
						app.vim.SetMode(vim.ModePicker)
						app.vim.SetContext(vim.CtxSidebar)
					}
					app.searchWasFocused = searchFocused
					if search.Changed() {
						app.rebuildFlatThreads()
					}

					if !compactHeader && strings.TrimSpace(app.sidebarQuery) != "" {
						clearBtn := ui.ButtonBase(c.Key("btn-sidebar-search-clear")).
							Label(m.SidebarSearchClear()).
							Tooltip(m.SidebarSearchClear()).
							KeepFocus().
							Shrink(0).
							Size(18, 18).
							Radius(RadiusSM).
							Cursor(ui.CursorPointer)
						clearCol := t.TextMuted
						if clearBtn.Hovered() {
							clearBtn.Background(rowHover)
							clearCol = t.Text
						}
						clearBtn.Children(func() {
							ui.Text(c, "✕").FontSize(10).TextColor(clearCol)
						})
						if clearBtn.Clicked() {
							app.sidebarQuery = ""
							app.rebuildFlatThreads()
						}
					}
				})

				renderCompactActionIcon := func(key string, icon *ui.SVG, label, tooltip string, disabled bool, onClick func()) {
					btn := ui.ButtonBase(c.Key(key)).
						Label(label).
						Tooltip(tooltip).
						Disabled(disabled).
						KeepFocus().
						Shrink(0).
						Size(iconBtnSize, iconBtnSize).
						Radius(RadiusMD).
						Center().
						Cursor(ui.CursorPointer).
						Transition(transitionInteractiveColors())
					glyphCol := t.TextMuted
					if disabled {
						glyphCol = t.TextMuted.Alpha(0.45)
					} else if btn.Hovered() {
						btn.Background(rowHover)
						glyphCol = t.Text
					}
					btn.Children(func() {
						ui.Icon(c, icon).Size(15, 15).TextColor(glyphCol)
					})
					if btn.Clicked() && !disabled {
						onClick()
					}
				}

				renderCompactActionIcon(
					"btn-open-picker",
					iconListFilter,
					m.SidebarPickerButton(),
					m.SidebarPickerButton()+" ("+pickerShortcut+")",
					false,
					func() { _ = reg.Execute(vim.ActionPickerOpen, nil) },
				)
				renderCompactActionIcon(
					"btn-sidebar-open-project",
					iconFolderPlus,
					m.SidebarOpenProject(),
					m.SidebarOpenProject()+" ("+openProjShortcut+")",
					false,
					func() { _ = reg.Execute(actionProjectOpenModal, nil) },
				)
				renderCompactActionIcon(
					"btn-sidebar-new-thread",
					iconSquarePen,
					m.SidebarNewThread(),
					m.SidebarNewThread()+" ("+newThreadShortcut+")",
					len(app.projects) == 0 || app.sessionCreateInFlight,
					func() { _ = reg.Execute(vim.ActionNewThread, nil) },
				)
			})

		// Classify threads for active sidebar view and T3 Code V2 Inbox drawers.
		hasQuery := strings.TrimSpace(app.sidebarQuery) != ""
		active := app.activeThread()
		viewMode := client.NormalizeSidebarGroupMode(app.sidebarView)
		sortOrder := client.NormalizeSidebarSortOrder(app.sidebarSort)
		var workingThreads, mainThreads, settledThreads []*threadItem
		if viewMode == client.SidebarGroupAttention {
			workingThreads, mainThreads, settledThreads = classifySidebarThreads(app, app.flatThreads)
		}

		renderEmptyThreadsCue := func() {
			ui.Column(c.Key("sidebar-empty-threads")).
				FillWidth().
				Center().
				Padding(Space5, SpaceSnug).
				Gap(Space2).
				Children(func() {
					ui.Text(c, m.SidebarProjectEmptyThreads()).
						FontSize(12).
						TextColor(t.TextMuted)
					if ui.Button(c.Key("btn-sidebar-empty-new-thread"), "+ "+m.SidebarNewThread()).
						KeepFocus().
						Disabled(app.sessionCreateInFlight).
						Padding(4, SpaceSnug).
						Radius(RadiusMD).
						Clicked() && !app.sessionCreateInFlight {
						app.createNewThread(app.activeProjectIndex())
					}
				})
		}

		// 3. Main Scrollable Thread List (6 classification modes)
		ui.Scroll(c.Key("sidebar-scroll")).Grow(1).FillWidth().Padding(Space1, SpaceTight).Children(func() {
			if len(app.projects) == 0 {
				ui.Column(c.Key("sidebar-empty-projects")).
					FillWidth().
					Center().
					Padding(Space5, SpaceSnug).
					Gap(SpaceSnug).
					Children(func() {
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
			if hasQuery && len(app.flatThreads) == 0 {
				ui.Column(c.Key("sidebar-search-empty")).
					FillWidth().
					Center().
					Padding(20, Space2).
					Children(func() {
						ui.Text(c, m.SidebarSearchEmpty(app.sidebarQuery)).
							FontSize(12).
							TextColor(t.TextMuted)
					})
				return
			}

			switch viewMode {
			case client.SidebarGroupProjects:
				ui.Column(c.Key("sidebar-view-projects")).
					FillWidth().
					Gap(Space2).
					Transition(transitionViewCrossfade()).
					Children(func() {
						for pIdx, pg := range app.projects {
							pIdx, pg := pIdx, pg
							app.renderProjectGroup(c, spec, pIdx, pg)
						}
					})

			case client.SidebarGroupAttention:
				if len(app.flatThreads) == 0 {
					renderEmptyThreadsCue()
					return
				}
				ui.Column(c.Key("sidebar-view-attention")).
					FillWidth().
					Gap(Space1).
					Transition(transitionViewCrossfade()).
					Children(func() {
						list := mainThreads
						if hasQuery {
							list = app.flatThreads
						}
						for _, th := range list {
							th := th
							app.renderT3ThreadRow(c, spec, th, active, false, false)
						}
					})

			case client.SidebarGroupStatus:
				allMatched := app.collectSidebarMatchedThreads()
				if len(allMatched) == 0 {
					renderEmptyThreadsCue()
					return
				}
				groups := app.buildStatusGroups(allMatched, sortOrder)
				ui.Column(c.Key("sidebar-view-status")).
					FillWidth().
					Gap(Space2).
					Transition(transitionViewCrossfade()).
					Children(func() {
						for _, g := range groups {
							app.renderSidebarCollapsibleGroup(c, spec, g, active, hasQuery)
						}
					})

			case client.SidebarGroupHost:
				allMatched := app.collectSidebarMatchedThreads()
				if len(allMatched) == 0 {
					renderEmptyThreadsCue()
					return
				}
				groups := app.buildHostGroups(allMatched, sortOrder)
				ui.Column(c.Key("sidebar-view-host")).
					FillWidth().
					Gap(Space2).
					Transition(transitionViewCrossfade()).
					Children(func() {
						for _, g := range groups {
							app.renderSidebarCollapsibleGroup(c, spec, g, active, hasQuery)
						}
					})

			case client.SidebarGroupHarness:
				allMatched := app.collectSidebarMatchedThreads()
				if len(allMatched) == 0 {
					renderEmptyThreadsCue()
					return
				}
				groups := app.buildHarnessGroups(allMatched, sortOrder)
				ui.Column(c.Key("sidebar-view-harness")).
					FillWidth().
					Gap(Space2).
					Transition(transitionViewCrossfade()).
					Children(func() {
						for _, g := range groups {
							app.renderSidebarCollapsibleGroup(c, spec, g, active, hasQuery)
						}
					})

			case client.SidebarGroupRecent:
				if len(app.flatThreads) == 0 {
					renderEmptyThreadsCue()
					return
				}
				ui.Column(c.Key("sidebar-view-recent")).
					FillWidth().
					Gap(Space1).
					Transition(transitionViewCrossfade()).
					Children(func() {
						for _, th := range app.flatThreads {
							th := th
							app.renderT3ThreadRow(c, spec, th, active, false, false)
						}
					})
			}
		})

		// 4. Bottom Pinned Collapsible Working & Settled Summary Sections (T3 Code V2 Inbox only)
		needsYouCount := app.countNeedsAttentionThreads()
		showBottomSections := len(app.projects) > 0 &&
			!hasQuery &&
			viewMode == client.SidebarGroupAttention &&
			(needsYouCount > 0 || len(workingThreads) > 0 || len(settledThreads) > 0)

		if showBottomSections {
			maxWorkingH := float32(220)
			maxSettledH := float32(116)
			if winH > 0 && winH < 640 {
				maxWorkingH = 152
				maxSettledH = 88
			}

			ui.Column(c.Key("sidebar-bottom-sections")).
				FillWidth().
				Padding(SpaceTight, SpaceTight).
				Gap(Space1).
				BorderWidth(1, 0, 0, 0).
				BorderColor(spec.Tokens.HairlineBorder).
				Children(func() {
					if len(workingThreads) > 0 {
						renderSidebarSectionHeader(
							c,
							spec,
							rowHover,
							"btn-sidebar-working-toggle",
							m.SidebarSectionWorking(),
							len(workingThreads),
							*workingExpanded,
							func() { *workingExpanded = !*workingExpanded },
							func() { app.renderSidebarNeedsYouCount(c, spec, rowHover, needsYouCount) },
						)
						if *workingExpanded {
							ui.Scroll(c.Key("sidebar-working-scroll")).
								MaxHeight(maxWorkingH).
								FillWidth().
								Children(func() {
									ui.Column(c.Key("sidebar-working-body")).
										FillWidth().
										Gap(Space1).
										Transition(transitionDisclosureBody()).
										Children(func() {
											for _, th := range workingThreads {
												th := th
												app.renderT3ThreadRow(c, spec, th, active, true, false)
											}
										})
								})
						}
					} else if needsYouCount > 0 {
						ui.Row(c.Key("sidebar-needs-you-row")).FillWidth().Padding(0, Space1).AlignItems(ui.Center).Children(func() {
							ui.Spacer(c)
							app.renderSidebarNeedsYouCount(c, spec, rowHover, needsYouCount)
						})
					}

					if len(settledThreads) > 0 {
						renderSidebarSectionHeader(
							c,
							spec,
							rowHover,
							"btn-sidebar-settled-toggle",
							m.SidebarSectionSettled(),
							len(settledThreads),
							*settledExpanded,
							func() { *settledExpanded = !*settledExpanded },
							nil,
						)
						if *settledExpanded {
							ui.Scroll(c.Key("sidebar-settled-scroll")).
								MaxHeight(maxSettledH).
								FillWidth().
								Children(func() {
									ui.Column(c.Key("sidebar-settled-body")).
										FillWidth().
										Gap(SpaceHair).
										Transition(transitionDisclosureBody()).
										Children(func() {
											for _, th := range settledThreads {
												th := th
												app.renderSettledCompactRow(c, spec, th, active)
											}
										})
								})
						}
					}
				})
		}

		// 5. Bottom compact icon footer bar: [settings] [monitor-smartphone] (shortcut lives in tooltips)
		footerPadH := SpaceSnug
		if compactHeader {
			footerPadH = Space2
		}
		ui.Row(c.Key("sidebar-footer")).
			Height(38).
			FillWidth().
			Padding(0, footerPadH).
			Gap(Space1).
			AlignItems(ui.Center).
			BorderWidth(1, 0, 0, 0).
			BorderColor(spec.Tokens.HairlineBorder).
			Children(func() {
				settingsBtn := ui.ButtonBase(c.Key("btn-sidebar-settings")).
					Label(m.SidebarSettings()).
					Tooltip(m.SidebarSettings() + " (" + settingsKeyHint + ")").
					KeepFocus().
					Shrink(0).
					Gap(Space1).
					Radius(RadiusMD).
					AlignItems(ui.Center).
					Justify(ui.Center).
					Cursor(ui.CursorPointer).
					Transition(transitionInteractiveColors())
				if len(app.diagnostics) > 0 {
					settingsBtn.Height(28).MinWidth(28).Padding(0, SpaceTight)
				} else {
					settingsBtn.Size(28, 28)
				}
				settingsCol := t.TextMuted
				if settingsBtn.Hovered() {
					settingsBtn.Background(rowHover)
					settingsCol = t.Text
				}
				settingsBtn.Children(func() {
					ui.Icon(c, iconSettings).Size(16, 16).TextColor(settingsCol)
					if len(app.diagnostics) > 0 {
						ui.Box(c).Size(6, 6).Radius(RadiusPill).Background(spec.Tokens.StatusApproval)
					}
				})
				if settingsBtn.Clicked() {
					_ = reg.Execute(actionSettingsOpen, nil)
				}

				hostsBtn := ui.ButtonBase(c.Key("btn-sidebar-hosts")).
					Label(m.RemoteModalTitle()).
					Tooltip(m.RemoteModalTitle()).
					KeepFocus().
					Shrink(0).
					Size(28, 28).
					Radius(RadiusMD).
					Center().
					Cursor(ui.CursorPointer).
					Transition(transitionInteractiveColors())
				hostsCol := t.TextMuted
				if hostsBtn.Hovered() {
					hostsBtn.Background(rowHover)
					hostsCol = t.Text
				}
				hostsBtn.Children(func() {
					ui.Icon(c, iconMonitorSmartphone).Size(16, 16).TextColor(hostsCol)
				})
				if hostsBtn.Clicked() {
					_ = reg.Execute(actionRemoteHostsOpen, nil)
				}

				ui.Spacer(c)
			})
	})
}

func isSidebarWorkingThread(app *App, th *threadItem) bool {
	if th == nil {
		return false
	}
	return app.isThreadRunning(th) ||
		th.PendingApproval != nil ||
		th.Status == protocol.SessionWaitingApproval
}

// sidebarMainSettledLimit caps how many settled (idle, no-attention) threads
// the main list shows; older settled threads move into the "Settled" drawer.
const sidebarMainSettledLimit = 12

// classifySidebarThreads splits threads into the pinned Working drawer, the
// main list, and the Settled drawer. The Settled drawer only holds older
// settled threads that are NOT already in the main list, so no thread is
// ever rendered twice outside a search.
func classifySidebarThreads(app *App, threads []*threadItem) (working, main, settled []*threadItem) {
	settledShown := 0
	for _, th := range threads {
		switch {
		case isSidebarWorkingThread(app, th):
			working = append(working, th)
		case th.NeedsAttention():
			main = append(main, th)
		case settledShown < sidebarMainSettledLimit:
			main = append(main, th)
			settledShown++
		default:
			settled = append(settled, th)
		}
	}
	return working, main, settled
}

// renderSidebarNeedsYouCount renders the quiet amber dot + "N need you" count
// that replaced the loud "Next Needs You" banner. Clicking it still runs
// ActionJumpNextNeedsYou so the keyboard and pointer paths stay identical.
func (app *App) renderSidebarNeedsYouCount(c *ui.Context, spec ThemeSpec, hoverBg ui.Color, count int) {
	if count <= 0 {
		return
	}
	t := c.Theme()
	m := app.msgs()
	reg := app.vim.Registry()
	label := m.SidebarNeedsYouCount(count)
	btn := ui.ButtonBase(c.Key("btn-sidebar-next-needs-you")).
		Label(m.SidebarJumpNeedsYou()).
		Tooltip(m.SidebarJumpNeedsYou()).
		KeepFocus().
		Shrink(0).
		Padding(SpaceHair, SpaceTight).
		Gap(Space1).
		Radius(RadiusMD).
		AlignItems(ui.Center).
		Cursor(ui.CursorPointer).
		Transition(transitionInteractiveColors())
	txtCol := t.TextMuted
	if btn.Hovered() {
		btn.Background(hoverBg)
		txtCol = t.Text
	}
	btn.Children(func() {
		ui.Box(c).Size(6, 6).Radius(RadiusPill).Background(spec.Tokens.StatusApproval)
		ui.Text(c.Key("sidebar-next-needs-you-text"), label).
			FontSize(11).
			FontFeatures("tnum").
			SingleLine().
			TextColor(txtCol).
			ContentTransition(contentTransitionNumeric())
	})
	if btn.Clicked() {
		_ = reg.Execute(vim.ActionJumpNextNeedsYou, nil)
	}
}

func renderSidebarSectionHeader(
	c *ui.Context,
	spec ThemeSpec,
	hoverBg ui.Color,
	key string,
	title string,
	count int,
	expanded bool,
	onToggle func(),
	trailing func(),
) {
	t := c.Theme()
	chevron := "›"
	if expanded {
		chevron = "⌄"
	}
	ui.Row(c.Key(key + "-row")).FillWidth().Gap(Space1).AlignItems(ui.Center).Children(func() {
		hdr := ui.ButtonBase(c.Key(key)).
			Label(title).
			KeepFocus().
			Grow(1).
			MinWidth(0).
			Padding(Space1, Space2).
			Gap(Space1).
			Radius(RadiusMD).
			AlignItems(ui.Center).
			Cursor(ui.CursorPointer).
			Transition(transitionInteractiveColors())
		txtCol := t.TextMuted
		if hdr.Hovered() {
			hdr.Background(hoverBg)
			txtCol = t.Text
		}
		hdr.Children(func() {
			ui.Text(c, chevron).
				FontSize(11).
				SingleLine().
				Shrink(0).
				Width(10).
				TextColor(txtCol)
			ui.Text(c, title).
				FontSize(11).
				FontWeight(600).
				SingleLine().
				TruncateMiddle().
				MinWidth(0).
				TextColor(txtCol)
			ui.Text(c.Key(key+"-count"), fmt.Sprintf("%d", count)).
				FontSize(11).
				FontFeatures("tnum").
				SingleLine().
				Shrink(0).
				TextColor(t.TextMuted).
				ContentTransition(contentTransitionNumeric())
			ui.Spacer(c)
		})
		if hdr.Clicked() {
			onToggle()
		}
		if trailing != nil {
			trailing()
		}
	})
}

func (app *App) renderT3ThreadRow(
	c *ui.Context,
	spec ThemeSpec,
	th *threadItem,
	active *threadItem,
	highlightedCard bool,
	omitProjectLine bool,
) {
	t := c.Theme()
	m := app.msgs()
	isSelected := active != nil && active.ID == th.ID
	rowRadius := NestedRadius(RadiusCard, SpaceTight)
	rowHover, rowSelected := sidebarRowStateBg(spec, app.insetCards)

	row := ui.Column(c.Key("thread-"+th.ID)).
		Role(ui.RoleButton).
		Label(th.Title).
		Focusable().
		TabStop(false).
		FillWidth().
		Padding(SpaceTight, Space2).
		Gap(3).
		Radius(rowRadius).
		Cursor(ui.CursorPointer).
		Transition(transitionInteractiveColors())

	// Selection and the Working drawer are expressed by the derived S1 ramp
	// alone (signoff D5-B): no hard rectangular borders on any card state.
	switch {
	case isSelected:
		row.Background(rowSelected)
	case row.Hovered():
		row.Background(rowHover)
	default:
		row.Background(spec.Transparent)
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
		if omitProjectLine {
			// Clean 2-line T3 Code card inside a Project folder:
			// Line 1: Bold primary Thread Title (with Flash jump highlight) + right-aligned Status or Age
			ui.Row(c).FillWidth().Gap(Space1).AlignItems(ui.Center).Children(func() {
				if app.isFlashActive() && app.flashRuntime != nil && app.flashRuntime.Query() != "" {
					ui.Box(c).Grow(1).MinWidth(0).Children(func() {
						app.renderFlashTextLine(c, spec, "thread:"+th.ID, th.Title, 13, t.Text, true)
					})
				} else {
					ui.Text(c, th.Title).
						FontSize(13).
						Bold().
						SingleLine().
						TruncateMiddle().
						MinWidth(0).
						Grow(1).
						TextColor(t.Text)
				}
				app.renderThreadLine1StatusOrAge(c, spec, th)
			})
		} else {
			// Line 1: 2-char tinted project badge + Project Name + right-aligned Age or semantic status pill
			ui.Row(c).FillWidth().Gap(Space1).AlignItems(ui.Center).Children(func() {
				projName := strings.TrimSpace(th.ProjectName)
				if projName != "" {
					badgeCode := projectBadgeCode(projName)
					badgeBg, badgeFg := projectBadgeTint(spec, th.ProjectID+"|"+projName)
					ui.Text(c, badgeCode).
						FontSize(9).
						Bold().
						SingleLine().
						Shrink(0).
						TextColor(badgeFg).
						Background(badgeBg).
						Padding(1, 4).
						Radius(RadiusSM)
					ui.Text(c, projName).
						FontSize(11).
						SingleLine().
						TruncateMiddle().
						MinWidth(0).
						TextColor(t.TextMuted).
						Grow(1)
				} else {
					ui.Text(c, "◌").
						FontSize(10).
						SingleLine().
						Shrink(0).
						TextColor(t.TextMuted)
					ui.Text(c, m.SidebarNoProject()).
						FontSize(11).
						SingleLine().
						TruncateMiddle().
						MinWidth(0).
						TextColor(t.TextMuted).
						Grow(1)
				}

				app.renderThreadLine1StatusOrAge(c, spec, th)
			})

			// Line 2: Bold primary Thread Title (with Flash jump highlight support)
			if app.isFlashActive() && app.flashRuntime != nil && app.flashRuntime.Query() != "" {
				ui.Box(c).FillWidth().MinWidth(0).Children(func() {
					app.renderFlashTextLine(c, spec, "thread:"+th.ID, th.Title, 13, t.Text, true)
				})
			} else {
				ui.Text(c, th.Title).
					FontSize(13).
					Bold().
					SingleLine().
					TruncateMiddle().
					MinWidth(0).
					FillWidth().
					TextColor(t.Text)
			}
		}

		// Line 3: fixed 14px worktree icon slot + branch + optional +N -M + right-aligned harness mark.
		// The slot keeps "main" and isolated branch names starting at the same x.
		ui.Row(c).FillWidth().Gap(Space1).AlignItems(ui.Center).Children(func() {
			branch := th.SourceBranch()
			if branch == "" {
				branch = "main"
			}
			ui.Box(c).Size(14, 14).Shrink(0).Center().Children(func() {
				ui.Icon(c, worktreeIcon(th.IsMainWorktree)).Size(12, 12).TextColor(t.TextMuted)
			})
			ui.Text(c, branch).
				FontSize(11).
				SingleLine().
				TruncateMiddle().
				MinWidth(0).
				TextColor(t.TextMuted).
				Grow(1)

			app.renderSidebarOverlapPill(c, spec, th)

			if th.Additions > 0 {
				ui.Text(c, fmt.Sprintf("+%d", th.Additions)).
					FontSize(10).
					FontFeatures("tnum").
					SingleLine().
					Shrink(0).
					TextColor(spec.BadgeAddition)
			}
			if th.Deletions > 0 {
				ui.Text(c, fmt.Sprintf("-%d", th.Deletions)).
					FontSize(10).
					FontFeatures("tnum").
					SingleLine().
					Shrink(0).
					TextColor(spec.BadgeDeletion)
			}

			_, shortName := harnessMarkAndShortName(th.Harness)
			renderBrandLogo(c, protocol.ResolveHarnessBrand(th.Harness), 13).
				Label(shortName).
				Tooltip(shortName)
		})
	})
}

func (app *App) renderThreadLine1StatusOrAge(c *ui.Context, spec ThemeSpec, th *threadItem) {
	t := c.Theme()
	m := app.msgs()

	// Status labels are glyph + colored text only (no tinted pill background).
	statusText := func(text, tip string, col ui.Color) {
		el := ui.Text(c, text).
			FontSize(10).
			FontWeight(500).
			SingleLine().
			Shrink(0).
			TextColor(col)
		if tip != "" {
			el.Tooltip(tip)
		}
	}

	switch {
	case th.PendingApproval != nil || th.Status == protocol.SessionWaitingApproval:
		tip := m.SidebarBadgeApproval()
		if th.PendingApproval != nil {
			cmd := strings.TrimSpace(th.PendingApproval.Command)
			if cmd == "" {
				cmd = strings.TrimSpace(th.PendingApproval.FilePath)
			}
			if cmd != "" {
				tip = m.SidebarSubtitleApproval(cmd)
			}
		}
		statusText("⚠ "+m.SidebarBadgeApproval(), tip, spec.Tokens.StatusApproval)
	case th.Status == protocol.SessionError:
		tip := m.SidebarBadgeError()
		if th.LastError != nil {
			rpcCopy := th.LastError.Error
			if localized := strings.TrimSpace(app.localizeRPCError(&rpcCopy)); localized != "" {
				tip = m.SidebarSubtitleError(localized)
			}
		}
		statusText("✕ "+m.SidebarBadgeError(), tip, spec.Tokens.StatusFailed)
	case app.isThreadRunning(th):
		statusText("◌ "+m.SidebarBadgeWorking(), "", spec.Tokens.StatusWorking)
	case strings.TrimSpace(th.Age) != "":
		ui.Text(c, th.Age).
			FontSize(11).
			FontFeatures("tnum").
			SingleLine().
			Shrink(0).
			TextColor(t.TextMuted)
	default:
		statusText("✓ "+m.SidebarBadgeDone(), "", spec.Tokens.StatusDone)
	}
}

func (app *App) renderSettledCompactRow(
	c *ui.Context,
	spec ThemeSpec,
	th *threadItem,
	active *threadItem,
) {
	t := c.Theme()
	isSelected := active != nil && active.ID == th.ID
	rowHover, rowSelected := sidebarRowStateBg(spec, app.insetCards)

	row := ui.Row(c.Key("settled-item-"+th.ID)).
		Role(ui.RoleButton).
		Label(th.Title).
		Focusable().
		TabStop(false).
		FillWidth().
		Padding(3, Space2).
		Gap(Space1).
		AlignItems(ui.Center).
		Radius(RadiusMD).
		Cursor(ui.CursorPointer).
		Transition(transitionInteractiveColors())
	if isSelected {
		row.Background(rowSelected)
	} else if row.Hovered() {
		row.Background(rowHover)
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
		projName := strings.TrimSpace(th.ProjectName)
		if projName != "" {
			code := projectBadgeCode(projName)
			bg, fg := projectBadgeTint(spec, th.ProjectID+"|"+projName)
			ui.Text(c, code).
				FontSize(9).
				Bold().
				SingleLine().
				Shrink(0).
				TextColor(fg).
				Background(bg).
				Padding(1, 3).
				Radius(RadiusSM)
		}
		ui.Text(c, th.Title).
			FontSize(11).
			SingleLine().
			TruncateMiddle().
			MinWidth(0).
			TextColor(t.Text).
			Grow(1)
		if strings.TrimSpace(th.Age) != "" {
			ui.Text(c, th.Age).
				FontSize(10).
				FontFeatures("tnum").
				SingleLine().
				Shrink(0).
				TextColor(t.TextMuted)
		}
	})
}

func (app *App) renderProjectGroup(c *ui.Context, spec ThemeSpec, projIdx int, pg *projectGroup) {
	t := c.Theme()
	m := app.msgs()
	active := app.activeThread()
	hasQuery := strings.TrimSpace(app.sidebarQuery) != ""
	rowHover, rowSelected := sidebarRowStateBg(spec, app.insetCards)

	sortedThreads := app.sortedThreadsForProject(pg)
	visibleThreads := make([]*threadItem, 0, len(sortedThreads))
	for _, th := range sortedThreads {
		if !hasQuery || app.indexOfThread(th.ID) >= 0 {
			visibleThreads = append(visibleThreads, th)
		}
	}
	if hasQuery && len(visibleThreads) == 0 {
		return
	}
	threadCount := len(pg.Threads)
	if hasQuery {
		threadCount = len(visibleThreads)
	}

	collapsed := !hasQuery && app.collapsedProjects[pg.ID]
	foldGlyph := "▾ "
	if collapsed {
		foldGlyph = "▸ "
	}

	ui.Column(c.Key("proj-" + pg.ID)).FillWidth().Gap(Space1).Children(func() {
		isSelectedProj := active == nil && projIdx == app.activeProjectIndex()
		ui.Row(c).FillWidth().Padding(SpaceHair, Space1).AlignItems(ui.Center).Gap(Space1).Children(func() {
			hdrRow := ui.Row(c.Key("proj-toggle-"+pg.ID)).
				Role(ui.RoleButton).
				Label(pg.Name).
				Focusable().
				TabStop(false).
				Grow(1).
				MinWidth(0).
				Padding(2, 4).
				Gap(Space1).
				Radius(RadiusSM).
				AlignItems(ui.Center).
				Cursor(ui.CursorPointer).
				Transition(transitionInteractiveColors())
			if isSelectedProj {
				hdrRow.Background(rowSelected)
			} else if hdrRow.Hovered() {
				hdrRow.Background(rowHover)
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
				code := projectBadgeCode(pg.Name)
				bg, fg := projectBadgeTint(spec, pg.ID+"|"+pg.Name)
				ui.Text(c, code).
					FontSize(9).
					Bold().
					SingleLine().
					Shrink(0).
					TextColor(fg).
					Background(bg).
					Padding(1, 4).
					Radius(RadiusSM)
				ui.Text(c, foldGlyph+pg.Name).
					FontSize(12).
					Bold().
					SingleLine().
					TruncateMiddle().
					MinWidth(0).
					TextColor(hdrTextCol).
					Grow(1)
				ui.Text(c.Key("proj-count-"+pg.ID), fmt.Sprintf("%d", threadCount)).
					FontSize(11).
					FontFeatures("tnum").
					SingleLine().
					Shrink(0).
					TextColor(t.TextMuted).
					ContentTransition(contentTransitionNumeric())
			})
			newBtn := ui.ButtonBase(c.Key("new-thread-"+pg.ID)).
				Label(m.SidebarNewThread()).
				Tooltip(m.SidebarNewThread()).
				KeepFocus().
				Disabled(app.sessionCreateInFlight).
				Shrink(0).
				Size(22, 22).
				Radius(RadiusSM).
				Cursor(ui.CursorPointer)
			newCol := t.TextMuted
			if newBtn.Hovered() {
				newBtn.Background(rowHover)
				newCol = t.Text
			}
			newBtn.Children(func() {
				ui.Text(c, "+").FontSize(12).TextColor(newCol)
			})
			if newBtn.Clicked() && !app.sessionCreateInFlight {
				if app.collapsedProjects != nil {
					app.collapsedProjects[pg.ID] = false
				}
				app.createNewThread(projIdx)
			}
		})

		if collapsed {
			return
		}

		ui.Column(c.Key("proj-threads-" + pg.ID)).
			FillWidth().
			Gap(Space1).
			Transition(transitionDisclosureBody()).
			Children(func() {
				if len(visibleThreads) == 0 && !hasQuery {
					ui.Row(c.Key("proj-empty-"+pg.ID)).
						FillWidth().
						Padding(SpaceTight, Space2).
						Gap(SpaceTight).
						AlignItems(ui.Center).
						Children(func() {
							ui.Text(c, m.SidebarProjectEmptyThreads()).
								FontSize(11).
								SingleLine().
								TruncateMiddle().
								MinWidth(0).
								TextColor(t.TextMuted).
								Grow(1)
						})
					return
				}
				for _, th := range visibleThreads {
					th := th
					app.renderT3ThreadRow(c, spec, th, active, false, true)
				}
			})
	})
}

func projectBadgeCode(name string) string {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return "--"
	}
	var out []rune
	for _, r := range trimmed {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			continue
		}
		if r > 0x7F && len(out) == 0 {
			// Wide non-ASCII scripts (e.g. CJK) fit best as a single crisp glyph inside the 2-char badge.
			return string(unicode.ToUpper(r))
		}
		out = append(out, unicode.ToUpper(r))
		if len(out) == 2 {
			break
		}
	}
	if len(out) == 0 {
		for _, r := range trimmed {
			return string(unicode.ToUpper(r))
		}
		return "--"
	}
	return string(out)
}

// projectBadgeTint picks a stable identity color for a project from the
// dedicated low-chroma IdentityPalette, never from Status* tokens.
func projectBadgeTint(spec ThemeSpec, projectKey string) (bg, fg ui.Color) {
	palette := spec.Tokens.IdentityPalette
	h := fnv.New32a()
	_, _ = h.Write([]byte(strings.ToLower(strings.TrimSpace(projectKey))))
	tint := palette[int(h.Sum32()%uint32(len(palette)))]
	if tint.A == 0 {
		tint = spec.UI.TextMuted
	}
	return tint.Alpha(0.16), tint
}

// sidebarHarnessTint keeps the harness glyph a quiet provenance mark: the
// glyph shape alone identifies the harness, color stays neutral.
func sidebarHarnessTint(spec ThemeSpec, _ protocol.HarnessKind) ui.Color {
	return spec.UI.TextMuted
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
func (app *App) renderSidebarOverlapPill(c *ui.Context, spec ThemeSpec, th *threadItem) {
	if th == nil || th.OverlapCount <= 0 {
		return
	}
	warnCol := spec.Tokens.StatusApproval
	badgeText := fmt.Sprintf("⚠\uFE0E %d", th.OverlapCount)
	tip := app.formatSidebarOverlapTooltip(th)
	a11yLabel := badgeText
	if tip != "" {
		a11yLabel = badgeText + " · " + tip
	}
	ui.Text(c, badgeText).
		Key("overlap-badge-"+th.ID).
		Role(ui.RoleStatus).
		Label(a11yLabel).
		Tooltip(tip).
		FontSize(10).
		Bold().
		SingleLine().
		Shrink(0).
		TextColor(warnCol).
		Background(spec.Tokens.TrayBg).
		Border(1, spec.Tokens.HairlineBorder).
		Padding(1, Space1).
		Radius(RadiusSM)
}

func (app *App) formatSidebarOverlapTooltip(th *threadItem) string {
	m := app.msgs()
	if th == nil || th.OverlapCount <= 0 {
		return ""
	}
	const maxFiles = 3
	seenFiles := make(map[string]bool, len(th.PeerOverlaps))
	var files []string
	seenPeers := make(map[string]bool)
	var peers []string

	for _, ov := range th.PeerOverlaps {
		fp := strings.TrimSpace(ov.FilePath)
		if fp != "" && !seenFiles[fp] {
			seenFiles[fp] = true
			files = append(files, fp)
		}
		for i, sid := range ov.SessionIDs {
			if sid == th.ID {
				continue
			}
			peerLabel := ""
			if i < len(ov.Branches) && strings.TrimSpace(ov.Branches[i]) != "" {
				peerLabel = strings.TrimSpace(ov.Branches[i])
			} else if i < len(ov.SessionTitles) && strings.TrimSpace(ov.SessionTitles[i]) != "" {
				peerLabel = strings.TrimSpace(ov.SessionTitles[i])
			} else if strings.TrimSpace(sid) != "" {
				peerLabel = strings.TrimSpace(sid)
			}
			if peerLabel != "" && !seenPeers[peerLabel] {
				seenPeers[peerLabel] = true
				peers = append(peers, peerLabel)
			}
		}
	}

	fileSummary := ""
	if len(files) > maxFiles {
		fileSummary = fmt.Sprintf("%s +%d", strings.Join(files[:maxFiles], ", "), len(files)-maxFiles)
	} else {
		fileSummary = strings.Join(files, ", ")
	}
	if fileSummary == "" {
		if len(peers) > 0 {
			return m.SidebarOverlapTooltipNoFiles(th.OverlapCount, strings.Join(peers, ", "))
		}
		return m.SidebarOverlapTooltipCountOnly(th.OverlapCount)
	}
	if len(peers) > 0 {
		return m.SidebarOverlapTooltip(th.OverlapCount, fileSummary, strings.Join(peers, ", "))
	}
	return m.SidebarOverlapTooltipNoPeers(th.OverlapCount, fileSummary)
}
