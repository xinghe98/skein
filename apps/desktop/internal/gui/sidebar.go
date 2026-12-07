package gui

import (
	"fmt"
	"hash/fnv"
	"runtime"
	"strings"
	"unicode"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
)

func (app *App) renderSidebar(_ ThemeSpec) {
	c := ui.Current()
	reg := app.vim.Registry()

	isCompact := func() bool {
		app.shellRev.Get()
		winW := c.Size().Get().Width
		effSide := app.effectiveSidebarWidth(winW)
		if w := app.sidebarWidthSig.Get(); w > 0 && w < effSide {
			effSide = w
		}
		return effSide > 0 && effSide < 220
	}

	col := ui.Column().Key("sidebar").
		Style(
			s.Width(s.Fill),
			s.Height(s.Fill),
			transitionInteractiveColors().attr(),
			s.Dynamic(func() s.Attr {
				app.shellRev.Get()
				app.themeRev.Get()
				app.vimRev.Get()
				spec := app.currentTheme()
				sidebarFocused := app.vimEnabled && app.vim.Mode() == vim.ModeNormal && app.vim.Context() == vim.CtxSidebar
				if app.insetCards {
					borderCol := spec.Tokens.HairlineBorder
					if sidebarFocused {
						borderCol = spec.Tokens.ActiveBorder
					}
					return s.Of(
						s.Background(spec.Tokens.CardBg),
						s.Radius(RadiusCard),
						s.Overflow(s.Clip),
						s.BorderWidth(BorderEmphasisWidth(spec.Dark, sidebarFocused)),
						s.BorderColor(borderCol),
					)
				}
				return s.Of(
					s.Background(spec.SidebarBg),
					s.Radius(0),
					s.BorderWidth(0, 1, 0, 0),
					s.BorderColor(spec.Tokens.HairlineBorder),
				)
			}),
		)
	col = animatePanelSlideEnter(app.hasRenderedFrame, col, -10, 0)

	// Persistent local UI state for bottom collapsible drawers (no App struct churn).
	workingExpanded := ui.NewSignal(true)
	settledExpanded := ui.NewSignal(false)

	rowHoverStyle := s.Dynamic(func() s.Attr {
		app.themeRev.Get()
		app.shellRev.Get()
		rowHover, _ := sidebarRowStateBg(app.currentTheme(), app.insetCards)
		return s.Of(s.Hover(s.Background(rowHover)), s.Pressed(s.Background(rowHover)))
	})

	col.Children(func() {
		// 1. Top Integrated Brand Header Bar (44px): Orca-style [traffic lights] skein [panel-left]
		ui.Row().Key("sidebar-header").
			Style(
				s.Width(s.Fill),
				s.Align(s.Center),
				s.Dynamic(func() s.Attr {
					app.shellRev.Get()
					app.themeRev.Get()
					app.vimRev.Get()
					spec := app.currentTheme()
					tb := computeTitleBarClearance(c.TitleBar().Get())
					shellPad := app.shellOuterInsets(tb)
					compactHeader := isCompact()
					sidebarFocused := app.vimEnabled && app.vim.Mode() == vim.ModeNormal && app.vim.Context() == vim.CtxSidebar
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
					return s.Of(
						s.Height(tb.Height),
						s.Padding(0, headerPadH, 0, padLeft),
						s.Gap(headerGap),
						s.BorderColor(headerBorderCol),
						s.BorderWidth(0, 0, headerBorderW, 0),
					)
				}),
			).
			DragWindow().
			Children(func() {
				ui.Text("skein").
					Style(s.FontSize(14), s.FontWeight(600), s.SingleLine(true), s.MinWidth(0), s.TextColor(s.Palette.Text)).
					TruncateMiddle()

				collapseBtn := ui.ButtonBase().Key("btn-collapse-sidebar").
					Group().
					Label(func() string {
						app.shellRev.Get()
						return app.msgs().HeaderToggleSidebar()
					}).
					Tooltip(func() string {
						app.shellRev.Get()
						return app.msgs().HeaderToggleSidebar()
					}).
					KeepFocus().
					Style(
						s.NoShrink(true),
						s.Radius(RadiusMD),
						s.Cursor(s.CursorPointer),
						s.Width(26),
						s.Height(26),
						transitionInteractiveColors().attr(),
						rowHoverStyle,
					)
				collapseBtn.Children(func() {
					ui.Icon(iconPanelLeft).Style(
						s.Width(16),
						s.Height(16),
						s.TextColor(s.Palette.TextMuted),
						s.GroupHover(s.TextColor(s.Palette.Text)),
					)
				})
				collapseBtn.OnClick(func() {
					_ = reg.Execute(vim.ActionToggleSidebar, nil)
				})

				ui.Spacer()
				app.renderSidebarGroupMenuTriggerAndPopover(isCompact)
			})

		// 2. Search + 3 compact action icons row: [search] Search   [list-filter] [folder-plus] [square-pen]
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

		ui.Row().Key("sidebar-search-row").
			Style(
				s.Width(s.Fill),
				s.Align(s.Center),
				s.Dynamic(func() s.Attr {
					searchRowPadH := SpaceSnug
					searchRowGap := Space1
					if isCompact() {
						searchRowPadH = SpaceTight
						searchRowGap = SpaceHair
					}
					return s.Of(
						s.Padding(SpaceTight, searchRowPadH, SpaceTight, searchRowPadH),
						s.Gap(searchRowGap),
					)
				}),
			).
			Children(func() {
				searchBox := ui.Row().Key("sidebar-search-box").
					Group().
					Style(
						s.Grow(1),
						s.MinWidth(0),
						s.Align(s.Center),
						s.Gap(Space1),
						s.Padding(SpaceHair, SpaceTight),
						s.Radius(RadiusMD),
						s.BorderWidth(1),
						transitionInteractiveColors().attr(),
						s.Dynamic(func() s.Attr {
							app.themeRev.Get()
							app.shellRev.Get()
							spec := app.currentTheme()
							rowHover, _ := sidebarRowStateBg(spec, app.insetCards)
							return s.Of(
								s.Background(spec.Transparent),
								s.BorderColor(spec.Transparent),
								s.Hover(s.Background(rowHover)),
								s.FocusWithin(
									s.Background(rowHover),
									s.BorderColor(s.Palette.Accent.Alpha(0.65)),
								),
							)
						}),
					)
				searchBox.Children(func() {
					ui.Icon(iconSearch).Style(
						s.Width(14),
						s.Height(14),
						s.NoShrink(true),
						s.TextColor(s.Palette.TextMuted),
						s.GroupFocusWithin(s.TextColor(s.Palette.Text)),
					)

					querySig := ensureString(&app.sidebarQuery)
					search := ui.TextInputBase(querySig).
						Placeholder(func() string {
							app.shellRev.Get()
							return app.msgs().SidebarSearchShort()
						}).
						OnTextKey(func(k ui.TextKey) bool {
							if k.Key == ui.KeyEscape && k.Mods == 0 {
								if !app.vimEnabled && (strings.TrimSpace(querySig.Peek()) != "" || strings.TrimSpace(k.Text()) != "") {
									querySig.Set("")
									k.SetText("")
									app.rebuildFlatThreads()
									app.notifySidebar()
									return true
								}
								app.returnToNormalFocus(vim.CtxSidebar)
								return true
							}
							if k.Key == ui.KeyEnter && k.Mods == 0 {
								querySig.Set(k.Text())
								app.rebuildFlatThreads()
								if len(app.flatThreads) > 0 {
									if th := app.activeThread(); th != nil {
										app.selectActiveThread(th)
									} else {
										app.selectActiveThread(app.flatThreads[0])
									}
								}
								app.notifySidebar()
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
						}).Key("sidebar-search").
						Ref(&app.searchHandle).
						Label(func() string {
							app.shellRev.Get()
							return app.msgs().SidebarSearchPlaceholder()
						}).
						Style(s.FontSize(12), s.Grow(1), s.MinWidth(0), s.Padding(Space1, 0))

					search.OnPressInside(func() {
						app.vim.SetMode(vim.ModePicker)
						app.vim.SetContext(vim.CtxSidebar)
						app.notifyVim()
					})
					search.OnFocus(func(focused bool) {
						if focused && !app.searchWasFocused {
							app.vim.SetMode(vim.ModePicker)
							app.vim.SetContext(vim.CtxSidebar)
							app.notifyVim()
						}
						app.searchWasFocused = focused
					})
					search.OnChange(func() {
						app.rebuildFlatThreads()
						app.notifySidebar()
					})

					ui.Show(func() bool {
						return !isCompact() && strings.TrimSpace(querySig.Get()) != ""
					}, func() {
						clearBtn := ui.ButtonBase().Key("btn-sidebar-search-clear").
							Group().
							Label(func() string {
								app.shellRev.Get()
								return app.msgs().SidebarSearchClear()
							}).
							Tooltip(func() string {
								app.shellRev.Get()
								return app.msgs().SidebarSearchClear()
							}).
							KeepFocus().
							Style(
								s.NoShrink(true),
								s.Radius(RadiusSM),
								s.Cursor(s.CursorPointer),
								s.Width(18),
								s.Height(18),
								rowHoverStyle,
							)
						clearBtn.Children(func() {
							ui.Text("✕").Style(
								s.FontSize(10),
								s.TextColor(s.Palette.TextMuted),
								s.GroupHover(s.TextColor(s.Palette.Text)),
							)
						})
						clearBtn.OnClick(func() {
							querySig.Set("")
							app.rebuildFlatThreads()
							app.notifySidebar()
						})
					})
				})

				renderCompactActionIcon := func(key string, icon *ui.SVG, labelFn, tooltipFn func() string, disabledFn, canClick func() bool, onClick func()) {
					btn := ui.ButtonBase().Key(key).
						Group().
						Label(labelFn).
						Tooltip(tooltipFn).
						KeepFocus().
						Style(
							s.NoShrink(true),
							s.Radius(RadiusMD),
							s.Align(s.Center),
							s.Justify(s.Center),
							s.Cursor(s.CursorPointer),
							transitionInteractiveColors().attr(),
							s.Dynamic(func() s.Attr {
								app.themeRev.Get()
								app.shellRev.Get()
								iconBtnSize := float32(26)
								if isCompact() {
									iconBtnSize = 24
								}
								if disabledFn != nil && disabledFn() {
									return s.Of(s.Width(iconBtnSize), s.Height(iconBtnSize))
								}
								rowHover, _ := sidebarRowStateBg(app.currentTheme(), app.insetCards)
								return s.Of(
									s.Width(iconBtnSize),
									s.Height(iconBtnSize),
									s.Hover(s.Background(rowHover)),
									s.Pressed(s.Background(rowHover)),
								)
							}),
						)
					if disabledFn != nil {
						btn.Disabled(disabledFn)
					}
					btn.Children(func() {
						ui.Icon(icon).Style(
							s.Width(15),
							s.Height(15),
							s.Dynamic(func() s.Attr {
								if disabledFn != nil && disabledFn() {
									return s.TextColor(s.Palette.TextMuted.Alpha(0.45))
								}
								return s.Of(
									s.TextColor(s.Palette.TextMuted),
									s.GroupHover(s.TextColor(s.Palette.Text)),
								)
							}),
						)
					})
					btn.OnClick(func() {
						if canClick == nil || canClick() {
							onClick()
						}
					})
				}

				renderCompactActionIcon(
					"btn-open-picker",
					iconListFilter,
					func() string { app.shellRev.Get(); return app.msgs().SidebarPickerButton() },
					func() string { app.shellRev.Get(); return app.msgs().SidebarPickerButton() + " (" + pickerShortcut + ")" },
					nil,
					nil,
					func() { _ = reg.Execute(vim.ActionPickerOpen, nil) },
				)
				renderCompactActionIcon(
					"btn-sidebar-open-project",
					iconFolderPlus,
					func() string { app.shellRev.Get(); return app.msgs().SidebarOpenProject() },
					func() string { app.shellRev.Get(); return app.msgs().SidebarOpenProject() + " (" + openProjShortcut + ")" },
					nil,
					nil,
					func() { _ = reg.Execute(actionProjectOpenModal, nil) },
				)
				renderCompactActionIcon(
					"btn-sidebar-new-thread",
					iconSquarePen,
					func() string { app.shellRev.Get(); return app.msgs().SidebarNewThread() },
					func() string { app.shellRev.Get(); return app.msgs().SidebarNewThread() + " (" + newThreadShortcut + ")" },
					func() bool {
						app.sidebarRev.Get()
						app.shellRev.Get()
						return len(app.projects) == 0 || app.sessionCreateInFlight
					},
					func() bool { return len(app.projects) > 0 && !app.sessionCreateInFlight },
					func() { _ = reg.Execute(vim.ActionNewThread, nil) },
				)
			})

		renderEmptyThreadsCue := func() {
			m := app.msgs()
			ui.Column().Key("sidebar-empty-threads").
				Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Padding(Space5, SpaceSnug), s.Gap(Space2)).
				Children(func() {
					ui.Text(m.SidebarProjectEmptyThreads()).
						Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
					ui.Button("+ "+m.SidebarNewThread()).Key("btn-sidebar-empty-new-thread").
						KeepFocus().
						Disabled(func() bool {
							app.sidebarRev.Get()
							app.shellRev.Get()
							return app.sessionCreateInFlight
						}).
						Style(s.Padding(4, SpaceSnug), s.Radius(RadiusMD)).
						OnClick(func() {
							if !app.sessionCreateInFlight {
								app.createNewThread(app.activeProjectIndex())
							}
						})
				})
		}

		// 3. Main Scrollable Thread List (6 classification modes)
		type sidebarStageKey struct {
			emptyProjects bool
			emptySearch   bool
			viewMode      client.SidebarGroupMode
		}
		ui.ScrollView().Key("sidebar-scroll").Style(s.Grow(1), s.Width(s.Fill), s.Padding(Space1, SpaceTight)).Children(func() {
			ui.DynamicOn(func() sidebarStageKey {
				app.sidebarRev.Get()
				app.shellRev.Get()
				hasQuery := strings.TrimSpace(ensureString(&app.sidebarQuery).Get()) != ""
				return sidebarStageKey{
					emptyProjects: len(app.projects) == 0,
					emptySearch:   hasQuery && len(app.flatThreads) == 0,
					viewMode:      client.NormalizeSidebarGroupMode(app.sidebarView),
				}
			}, func(stage sidebarStageKey) {
				if stage.emptyProjects {
					ui.Column().Key("sidebar-empty-projects").
						Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Padding(Space5, SpaceSnug), s.Gap(SpaceSnug)).
						Children(func() {
							ui.Text(func() string {
								app.shellRev.Get()
								return app.msgs().EmptyLandingTitle()
							}).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
							ui.Button(func() string {
								app.shellRev.Get()
								return "+ " + app.msgs().EmptyLandingOpenBtn()
							}).Key("btn-sidebar-empty-open").
								KeepFocus().Style(s.Padding(5, SpaceSnug)).
								OnClick(func() {
									app.openProjectModal(false)
								})
						})
					return
				}
				if stage.emptySearch {
					ui.Column().Key("sidebar-search-empty").
						Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Padding(20, Space2)).
						Children(func() {
							ui.Text(func() string {
								app.shellRev.Get()
								return app.msgs().SidebarSearchEmpty(ensureString(&app.sidebarQuery).Get())
							}).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
						})
					return
				}

				gap := Space2
				if stage.viewMode == client.SidebarGroupAttention || stage.viewMode == client.SidebarGroupRecent {
					gap = Space1
				}
				ui.Column().Key("sidebar-view-"+string(stage.viewMode)).
					Style(s.Width(s.Fill), s.Gap(gap), transitionViewCrossfade().attr()).
					Children(func() {
						ui.Dynamic(func() {
							app.sidebarRev.Get()
							app.themeRev.Get()
							app.vimRev.Get()
							app.shellRev.Get()
							app.overlayRev.Get()
							hasQuery := strings.TrimSpace(ensureString(&app.sidebarQuery).Get()) != ""
							spec := app.currentTheme()
							active := app.activeThread()
							sortOrder := client.NormalizeSidebarSortOrder(app.sidebarSort)

							switch stage.viewMode {
							case client.SidebarGroupProjects:
								for pIdx, pg := range app.projects {
									pIdx, pg := pIdx, pg
									app.renderProjectGroup(spec, pIdx, pg)
								}

							case client.SidebarGroupAttention:
								if len(app.flatThreads) == 0 {
									renderEmptyThreadsCue()
									return
								}
								_, mainThreads, _ := classifySidebarThreads(app, app.flatThreads)
								list := mainThreads
								if hasQuery {
									list = app.flatThreads
								}
								for _, th := range list {
									th := th
									app.renderT3ThreadRow(spec, th, active, false, false)
								}

							case client.SidebarGroupStatus:
								allMatched := app.collectSidebarMatchedThreads()
								if len(allMatched) == 0 {
									renderEmptyThreadsCue()
									return
								}
								groups := app.buildStatusGroups(allMatched, sortOrder)
								for _, g := range groups {
									app.renderSidebarCollapsibleGroup(spec, g, active, hasQuery)
								}

							case client.SidebarGroupHost:
								allMatched := app.collectSidebarMatchedThreads()
								if len(allMatched) == 0 {
									renderEmptyThreadsCue()
									return
								}
								groups := app.buildHostGroups(allMatched, sortOrder)
								for _, g := range groups {
									app.renderSidebarCollapsibleGroup(spec, g, active, hasQuery)
								}

							case client.SidebarGroupHarness:
								allMatched := app.collectSidebarMatchedThreads()
								if len(allMatched) == 0 {
									renderEmptyThreadsCue()
									return
								}
								groups := app.buildHarnessGroups(allMatched, sortOrder)
								for _, g := range groups {
									app.renderSidebarCollapsibleGroup(spec, g, active, hasQuery)
								}

							case client.SidebarGroupRecent:
								if len(app.flatThreads) == 0 {
									renderEmptyThreadsCue()
									return
								}
								for _, th := range app.flatThreads {
									th := th
									app.renderT3ThreadRow(spec, th, active, false, false)
								}
							}
						})
					})
			})
		})

		// 4. Bottom Pinned Collapsible Working & Settled Summary Sections (T3 Code V2 Inbox only)
		ui.Dynamic(func() {
			app.sidebarRev.Get()
			app.shellRev.Get()
			app.themeRev.Get()
			app.vimRev.Get()
			app.overlayRev.Get()
			hasQuery := strings.TrimSpace(ensureString(&app.sidebarQuery).Get()) != ""
			viewMode := client.NormalizeSidebarGroupMode(app.sidebarView)
			if len(app.projects) == 0 || hasQuery || viewMode != client.SidebarGroupAttention {
				return
			}
			workingThreads, _, settledThreads := classifySidebarThreads(app, app.flatThreads)
			needsYouCount := app.countNeedsAttentionThreads()
			if needsYouCount == 0 && len(workingThreads) == 0 && len(settledThreads) == 0 {
				return
			}

			spec := app.currentTheme()
			m := app.msgs()
			active := app.activeThread()
			rowHover, _ := sidebarRowStateBg(spec, app.insetCards)

			ui.Column().Key("sidebar-bottom-sections").
				Style(
					s.Width(s.Fill),
					s.Padding(SpaceTight, SpaceTight),
					s.Gap(Space1),
					s.BorderColor(spec.Tokens.HairlineBorder),
					s.BorderWidth(1, 0, 0, 0),
				).
				Children(func() {
					if len(workingThreads) > 0 {
						renderSidebarSectionHeader(
							rowHover,
							"btn-sidebar-working-toggle",
							m.SidebarSectionWorking(),
							len(workingThreads),
							workingExpanded,
							func() { workingExpanded.Set(!workingExpanded.Peek()) },
							func() { app.renderSidebarNeedsYouCount(spec, rowHover, needsYouCount) },
						)
						ui.Show(workingExpanded, func() {
							ui.ScrollView().Key("sidebar-working-scroll").
								Style(
									s.MaxHeight(func() s.Length {
										if winH := c.Size().Get().Height; winH > 0 && winH < 640 {
											return s.Px(152)
										}
										return s.Px(220)
									}),
									s.Width(s.Fill),
								).
								Children(func() {
									ui.Column().Key("sidebar-working-body").
										Style(s.Width(s.Fill), s.Gap(Space1), transitionDisclosureBody().attr()).
										Children(func() {
											for _, th := range workingThreads {
												th := th
												app.renderT3ThreadRow(spec, th, active, true, false)
											}
										})
								})
						})
					} else if needsYouCount > 0 {
						ui.Row().Key("sidebar-needs-you-row").Style(s.Width(s.Fill), s.Padding(0, Space1), s.Align(s.Center)).Children(func() {
							ui.Spacer()
							app.renderSidebarNeedsYouCount(spec, rowHover, needsYouCount)
						})
					}

					if len(settledThreads) > 0 {
						renderSidebarSectionHeader(
							rowHover,
							"btn-sidebar-settled-toggle",
							m.SidebarSectionSettled(),
							len(settledThreads),
							settledExpanded,
							func() { settledExpanded.Set(!settledExpanded.Peek()) },
							nil,
						)
						ui.Show(settledExpanded, func() {
							ui.ScrollView().Key("sidebar-settled-scroll").
								Style(
									s.MaxHeight(func() s.Length {
										if winH := c.Size().Get().Height; winH > 0 && winH < 640 {
											return s.Px(88)
										}
										return s.Px(116)
									}),
									s.Width(s.Fill),
								).
								Children(func() {
									ui.Column().Key("sidebar-settled-body").
										Style(s.Width(s.Fill), s.Gap(SpaceHair), transitionDisclosureBody().attr()).
										Children(func() {
											for _, th := range settledThreads {
												th := th
												app.renderSettledCompactRow(spec, th, active)
											}
										})
								})
						})
					}
				})
		})

		// 5. Bottom compact icon footer bar: [settings] [monitor-smartphone] (shortcut lives in tooltips)
		ui.Row().Key("sidebar-footer").
			Style(
				s.Height(38),
				s.Width(s.Fill),
				s.Gap(Space1),
				s.Align(s.Center),
				s.BorderWidth(1, 0, 0, 0),
				s.Dynamic(func() s.Attr {
					app.themeRev.Get()
					app.shellRev.Get()
					footerPadH := SpaceSnug
					if isCompact() {
						footerPadH = Space2
					}
					return s.Of(
						s.Padding(0, footerPadH),
						s.BorderColor(app.currentTheme().Tokens.HairlineBorder),
					)
				}),
			).
			Children(func() {
				settingsBtn := ui.ButtonBase().Key("btn-sidebar-settings").
					Group().
					Label(func() string {
						app.shellRev.Get()
						return app.msgs().SidebarSettings()
					}).
					Tooltip(func() string {
						app.shellRev.Get()
						return app.msgs().SidebarSettings() + " (" + settingsKeyHint + ")"
					}).
					KeepFocus().
					Style(
						s.NoShrink(true),
						s.Gap(Space1),
						s.Radius(RadiusMD),
						s.Align(s.Center),
						s.Justify(s.Center),
						s.Cursor(s.CursorPointer),
						transitionInteractiveColors().attr(),
						s.Dynamic(func() s.Attr {
							app.shellRev.Get()
							app.settingsRev.Get()
							app.themeRev.Get()
							rowHover, _ := sidebarRowStateBg(app.currentTheme(), app.insetCards)
							if len(app.diagnostics) > 0 {
								return s.Of(
									s.Height(28),
									s.MinWidth(28),
									s.Padding(s.Pad(0, SpaceTight)),
									s.Hover(s.Background(rowHover)),
									s.Pressed(s.Background(rowHover)),
								)
							}
							return s.Of(
								s.Width(28),
								s.Height(28),
								s.Hover(s.Background(rowHover)),
								s.Pressed(s.Background(rowHover)),
							)
						}),
					)
				settingsBtn.Children(func() {
					ui.Icon(iconSettings).Style(
						s.Width(16),
						s.Height(16),
						s.TextColor(s.Palette.TextMuted),
						s.GroupHover(s.TextColor(s.Palette.Text)),
					)
					ui.Show(func() bool {
						app.shellRev.Get()
						app.settingsRev.Get()
						return len(app.diagnostics) > 0
					}, func() {
						ui.Box().Style(
							s.Width(6),
							s.Height(6),
							s.Radius(RadiusPill),
							s.Background(func() s.Color {
								app.themeRev.Get()
								return app.currentTheme().Tokens.StatusApproval
							}),
						)
					})
				})
				settingsBtn.OnClick(func() {
					_ = reg.Execute(actionSettingsOpen, nil)
				})

				hostsBtn := ui.ButtonBase().Key("btn-sidebar-hosts").
					Group().
					Label(func() string {
						app.shellRev.Get()
						return app.msgs().RemoteModalTitle()
					}).
					Tooltip(func() string {
						app.shellRev.Get()
						return app.msgs().RemoteModalTitle()
					}).
					KeepFocus().
					Style(
						s.NoShrink(true),
						s.Radius(RadiusMD),
						s.Align(s.Center),
						s.Justify(s.Center),
						s.Cursor(s.CursorPointer),
						s.Width(28),
						s.Height(28),
						transitionInteractiveColors().attr(),
						rowHoverStyle,
					)
				hostsBtn.Children(func() {
					ui.Icon(iconMonitorSmartphone).Style(
						s.Width(16),
						s.Height(16),
						s.TextColor(s.Palette.TextMuted),
						s.GroupHover(s.TextColor(s.Palette.Text)),
					)
				})
				hostsBtn.OnClick(func() {
					_ = reg.Execute(actionRemoteHostsOpen, nil)
				})

				ui.Spacer()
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
func (app *App) renderSidebarNeedsYouCount(spec ThemeSpec, hoverBg s.Color, count int) {
	if count <= 0 {
		return
	}

	m := app.msgs()
	reg := app.vim.Registry()
	label := m.SidebarNeedsYouCount(count)
	btn := ui.ButtonBase().Key("btn-sidebar-next-needs-you").
		Group().
		Label(m.SidebarJumpNeedsYou()).
		Tooltip(m.SidebarJumpNeedsYou()).
		KeepFocus().
		Style(
			s.NoShrink(true),
			s.Padding(SpaceHair, SpaceTight),
			s.Gap(Space1),
			s.Radius(RadiusMD),
			s.Align(s.Center),
			s.Cursor(s.CursorPointer),
			transitionInteractiveColors().attr(),
			s.Hover(s.Background(hoverBg)),
			s.Pressed(s.Background(hoverBg)),
		)
	btn.Children(func() {
		ui.Box().Style(s.Width(6), s.Height(6), s.Radius(RadiusPill), s.Background(spec.Tokens.StatusApproval))
		ui.Text(label).Key("sidebar-next-needs-you-text").
			Style(
				s.FontSize(11),
				s.FontFeatures("tnum"),
				s.SingleLine(true),
				s.TextColor(s.Palette.TextMuted),
				s.GroupHover(s.TextColor(s.Palette.Text)),
			).
			ContentTransition(contentTransitionNumeric())
	})
	btn.OnClick(func() {
		_ = reg.Execute(vim.ActionJumpNextNeedsYou, nil)
	})
}

func renderSidebarSectionHeader(
	hoverBg s.Color,
	key string,
	title string,
	count int,
	expanded *ui.Signal[bool],
	onToggle func(),
	trailing func(),
) {
	ui.Row().Key(key+"-row").Style(s.Width(s.Fill), s.Gap(Space1), s.Align(s.Center)).Children(func() {
		hdr := ui.ButtonBase().Key(key).
			Group().
			Label(title).
			KeepFocus().
			Style(
				s.Grow(1),
				s.MinWidth(0),
				s.Padding(Space1, Space2),
				s.Gap(Space1),
				s.Radius(RadiusMD),
				s.Align(s.Center),
				s.Cursor(s.CursorPointer),
				transitionInteractiveColors().attr(),
				s.Hover(s.Background(hoverBg)),
				s.Pressed(s.Background(hoverBg)),
			)
		hdr.Children(func() {
			ui.Text(func() string {
				if expanded.Get() {
					return "⌄"
				}
				return "›"
			}).Style(
				s.FontSize(11),
				s.SingleLine(true),
				s.NoShrink(true),
				s.Width(10),
				s.TextColor(s.Palette.TextMuted),
				s.GroupHover(s.TextColor(s.Palette.Text)),
			)
			ui.Text(title).
				Style(
					s.FontSize(11),
					s.FontWeight(600),
					s.SingleLine(true),
					s.MinWidth(0),
					s.TextColor(s.Palette.TextMuted),
					s.GroupHover(s.TextColor(s.Palette.Text)),
				).TruncateMiddle()

			ui.Textf("%d", count).Key(key+"-count").
				Style(s.FontSize(11), s.FontFeatures("tnum"), s.SingleLine(true), s.NoShrink(true), s.TextColor(s.Palette.TextMuted)).
				ContentTransition(contentTransitionNumeric())
			ui.Spacer()
		})
		hdr.OnClick(func() {
			onToggle()
		})
		if trailing != nil {
			trailing()
		}
	})
}

func (app *App) renderT3ThreadRow(
	spec ThemeSpec,
	th *threadItem,
	active *threadItem,
	highlightedCard bool,
	omitProjectLine bool,
) {
	m := app.msgs()
	isSelected := active != nil && active.ID == th.ID
	rowRadius := NestedRadius(RadiusCard, SpaceTight)
	rowHover, rowSelected := sidebarRowStateBg(spec, app.insetCards)

	// Selection and the Working drawer are expressed by the derived S1 ramp
	// alone (signoff D5-B): no hard rectangular borders on any card state.
	bgStyle := s.Of(
		s.Background(spec.Transparent),
		s.Hover(s.Background(rowHover)),
		s.Pressed(s.Background(rowHover)),
	)
	if isSelected {
		bgStyle = s.Background(rowSelected)
	}

	row := ui.Column().Key("thread-"+th.ID).
		Role(ui.RoleButton).
		Label(th.Title).
		KeepFocus().
		TabStop(false).
		Style(
			s.Width(s.Fill),
			s.Padding(SpaceTight, Space2),
			s.Gap(3),
			s.Radius(rowRadius),
			s.Cursor(s.CursorPointer),
			transitionInteractiveColors().attr(),
			bgStyle,
		)

	row.OnClick(func() {
		app.returnToNormalFocus(vim.CtxSidebar)
		for pi, pg := range app.projects {
			if pg.ID == th.ProjectID {
				app.selectedProjIdx = pi
				break
			}
		}
		app.selectActiveThread(th)
	})

	row.Children(func() {
		if omitProjectLine {
			// Clean 2-line T3 Code card inside a Project folder:
			// Line 1: Bold primary Thread Title (with Flash jump highlight) + right-aligned Status or Age
			ui.Row().Style(s.Width(s.Fill), s.Gap(Space1), s.Align(s.Center)).Children(func() {
				if app.isFlashActive() && app.flashRuntime != nil && app.flashRuntime.Query() != "" {
					ui.Box().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
						app.renderFlashTextLine(spec, "thread:"+th.ID, th.Title, 13, s.Palette.Text, true)
					})
				} else {
					ui.Text(th.Title).
						Style(s.FontSize(13), s.FontWeight(s.Bold), s.SingleLine(true), s.MinWidth(0), s.Grow(1), s.TextColor(s.Palette.Text)).
						TruncateMiddle()
				}
				app.renderThreadLine1StatusOrAge(spec, th)
			})
		} else {
			// Line 1: 2-char tinted project badge + Project Name + right-aligned Age or semantic status pill
			ui.Row().Style(s.Width(s.Fill), s.Gap(Space1), s.Align(s.Center)).Children(func() {
				projName := strings.TrimSpace(th.ProjectName)
				if projName != "" {
					badgeCode := projectBadgeCode(projName)
					badgeBg, badgeFg := projectBadgeTint(spec, th.ProjectID+"|"+projName)
					ui.Text(badgeCode).
						Style(s.FontSize(9), s.FontWeight(s.Bold), s.SingleLine(true), s.NoShrink(true), s.TextColor(badgeFg), s.Background(badgeBg), s.Padding(1, 4), s.Radius(RadiusSM))
					ui.Text(projName).
						Style(s.FontSize(11), s.SingleLine(true), s.MinWidth(0), s.TextColor(s.Palette.TextMuted), s.Grow(1)).
						TruncateMiddle()
				} else {
					ui.Text("◌").
						Style(s.FontSize(10), s.SingleLine(true), s.NoShrink(true), s.TextColor(s.Palette.TextMuted))
					ui.Text(m.SidebarNoProject()).
						Style(s.FontSize(11), s.SingleLine(true), s.MinWidth(0), s.TextColor(s.Palette.TextMuted), s.Grow(1)).
						TruncateMiddle()
				}

				app.renderThreadLine1StatusOrAge(spec, th)
			})

			// Line 2: Bold primary Thread Title (with Flash jump highlight support)
			if app.isFlashActive() && app.flashRuntime != nil && app.flashRuntime.Query() != "" {
				ui.Box().Style(s.Width(s.Fill), s.MinWidth(0)).Children(func() {
					app.renderFlashTextLine(spec, "thread:"+th.ID, th.Title, 13, s.Palette.Text, true)
				})
			} else {
				ui.Text(th.Title).
					Style(s.FontSize(13), s.FontWeight(s.Bold), s.SingleLine(true), s.MinWidth(0), s.Width(s.Fill), s.TextColor(s.Palette.Text)).
					TruncateMiddle()
			}
		}

		// Line 3: fixed 14px worktree icon slot + branch + optional +N -M + right-aligned harness mark.
		// The slot keeps "main" and isolated branch names starting at the same x.
		ui.Row().Style(s.Width(s.Fill), s.Gap(Space1), s.Align(s.Center)).Children(func() {
			branch := th.SourceBranch()
			if branch == "" {
				branch = "main"
			}
			ui.Box().Style(s.Width(14), s.Height(14), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				ui.Icon(worktreeIcon(th.IsMainWorktree)).Style(s.Width(12), s.Height(12), s.TextColor(s.Palette.TextMuted))
			})
			ui.Text(branch).
				Style(s.FontSize(11), s.SingleLine(true), s.MinWidth(0), s.TextColor(s.Palette.TextMuted), s.Grow(1)).
				TruncateMiddle()

			app.renderSidebarOverlapPill(spec, th)

			if th.Additions > 0 {
				ui.Textf("+%d", th.Additions).
					Style(s.FontSize(10), s.FontFeatures("tnum"), s.SingleLine(true), s.NoShrink(true), s.TextColor(spec.BadgeAddition))
			}
			if th.Deletions > 0 {
				ui.Textf("-%d", th.Deletions).
					Style(s.FontSize(10), s.FontFeatures("tnum"), s.SingleLine(true), s.NoShrink(true), s.TextColor(spec.BadgeDeletion))
			}

			_, shortName := harnessMarkAndShortName(th.Harness)
			renderBrandLogo(protocol.ResolveHarnessBrand(th.Harness), 13).
				Label(shortName).
				Tooltip(shortName)
		})
	})
}

func (app *App) renderThreadLine1StatusOrAge(spec ThemeSpec, th *threadItem) {
	m := app.msgs()

	// Status labels are glyph + colored text only (no tinted pill background).
	statusText := func(text, tip string, col s.Color) {
		el := ui.Text(text).
			Style(s.FontSize(10), s.FontWeight(500), s.SingleLine(true), s.NoShrink(true), s.TextColor(col))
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
		ui.Text(th.Age).
			Style(s.FontSize(11), s.FontFeatures("tnum"), s.SingleLine(true), s.NoShrink(true), s.TextColor(s.Palette.TextMuted))
	default:
		statusText("✓ "+m.SidebarBadgeDone(), "", spec.Tokens.StatusDone)
	}
}

func (app *App) renderSettledCompactRow(
	spec ThemeSpec,
	th *threadItem,
	active *threadItem,
) {
	isSelected := active != nil && active.ID == th.ID
	rowHover, rowSelected := sidebarRowStateBg(spec, app.insetCards)

	bgStyle := s.Of(
		s.Hover(s.Background(rowHover)),
		s.Pressed(s.Background(rowHover)),
	)
	if isSelected {
		bgStyle = s.Background(rowSelected)
	}

	row := ui.Row().Key("settled-item-"+th.ID).
		Role(ui.RoleButton).
		Label(th.Title).
		KeepFocus().
		TabStop(false).
		Style(
			s.Width(s.Fill),
			s.Padding(3, Space2),
			s.Gap(Space1),
			s.Align(s.Center),
			s.Radius(RadiusMD),
			s.Cursor(s.CursorPointer),
			transitionInteractiveColors().attr(),
			bgStyle,
		)

	row.OnClick(func() {
		app.returnToNormalFocus(vim.CtxSidebar)
		for pi, pg := range app.projects {
			if pg.ID == th.ProjectID {
				app.selectedProjIdx = pi
				break
			}
		}
		app.selectActiveThread(th)
	})
	row.Children(func() {
		projName := strings.TrimSpace(th.ProjectName)
		if projName != "" {
			code := projectBadgeCode(projName)
			bg, fg := projectBadgeTint(spec, th.ProjectID+"|"+projName)
			ui.Text(code).
				Style(s.FontSize(9), s.FontWeight(s.Bold), s.SingleLine(true), s.NoShrink(true), s.TextColor(fg), s.Background(bg), s.Padding(1, 3), s.Radius(RadiusSM))
		}
		ui.Text(th.Title).
			Style(s.FontSize(11), s.SingleLine(true), s.MinWidth(0), s.TextColor(s.Palette.Text), s.Grow(1)).
			TruncateMiddle()

		if strings.TrimSpace(th.Age) != "" {
			ui.Text(th.Age).
				Style(s.FontSize(10), s.FontFeatures("tnum"), s.SingleLine(true), s.NoShrink(true), s.TextColor(s.Palette.TextMuted))
		}
	})
}

func (app *App) renderProjectGroup(spec ThemeSpec, projIdx int, pg *projectGroup) {
	m := app.msgs()
	active := app.activeThread()
	hasQuery := strings.TrimSpace(ensureString(&app.sidebarQuery).Get()) != ""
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

	ui.Column().Key("proj-"+pg.ID).Style(s.Width(s.Fill), s.Gap(Space1)).Children(func() {
		isSelectedProj := active == nil && projIdx == app.activeProjectIndex()
		ui.Row().Style(s.Width(s.Fill), s.Padding(SpaceHair, Space1), s.Align(s.Center), s.Gap(Space1)).Children(func() {
			hdrBgStyle := s.Of(
				s.Hover(s.Background(rowHover)),
				s.Pressed(s.Background(rowHover)),
			)
			if isSelectedProj {
				hdrBgStyle = s.Background(rowSelected)
			}

			hdrRow := ui.Row().Key("proj-toggle-"+pg.ID).
				Group().
				Role(ui.RoleButton).
				Label(pg.Name).
				KeepFocus().
				TabStop(false).
				Style(
					s.Grow(1),
					s.MinWidth(0),
					s.Padding(2, 4),
					s.Gap(Space1),
					s.Radius(RadiusSM),
					s.Align(s.Center),
					s.Cursor(s.CursorPointer),
					transitionInteractiveColors().attr(),
					hdrBgStyle,
				)

			hdrRow.OnClick(func() {
				if app.collapsedProjects == nil {
					app.collapsedProjects = make(map[string]bool)
				}
				app.selectedProjIdx = projIdx
				app.selectedProjectID = pg.ID
				app.collapsedProjects[pg.ID] = !app.collapsedProjects[pg.ID]
				app.rebuildFlatThreads()
				app.returnToNormalFocus(vim.CtxSidebar)
				app.notifySidebar()
			})
			hdrRow.Children(func() {
				hdrTextCol := s.Palette.TextMuted
				if isSelectedProj {
					hdrTextCol = s.Palette.Text
				}
				code := projectBadgeCode(pg.Name)
				bg, fg := projectBadgeTint(spec, pg.ID+"|"+pg.Name)
				ui.Text(code).
					Style(s.FontSize(9), s.FontWeight(s.Bold), s.SingleLine(true), s.NoShrink(true), s.TextColor(fg), s.Background(bg), s.Padding(1, 4), s.Radius(RadiusSM))
				ui.Text(foldGlyph+pg.Name).
					Style(
						s.FontSize(12),
						s.FontWeight(s.Bold),
						s.SingleLine(true),
						s.MinWidth(0),
						s.TextColor(hdrTextCol),
						s.GroupHover(s.TextColor(s.Palette.Text)),
						s.Grow(1),
					).TruncateMiddle()

				ui.Textf("%d", threadCount).Key("proj-count-"+pg.ID).
					Style(s.FontSize(11), s.FontFeatures("tnum"), s.SingleLine(true), s.NoShrink(true), s.TextColor(s.Palette.TextMuted)).
					ContentTransition(contentTransitionNumeric())
			})
			newBtn := ui.ButtonBase().Key("new-thread-"+pg.ID).
				Group().
				Label(m.SidebarNewThread()).
				Tooltip(m.SidebarNewThread()).
				KeepFocus().
				Disabled(app.sessionCreateInFlight).
				Style(
					s.NoShrink(true),
					s.Radius(RadiusSM),
					s.Cursor(s.CursorPointer),
					s.Width(22),
					s.Height(22),
					s.Hover(s.Background(rowHover)),
					s.Pressed(s.Background(rowHover)),
				)
			newBtn.Children(func() {
				ui.Text("+").Style(
					s.FontSize(12),
					s.TextColor(s.Palette.TextMuted),
					s.GroupHover(s.TextColor(s.Palette.Text)),
				)
			})
			newBtn.OnClick(func() {
				if !app.sessionCreateInFlight {
					if app.collapsedProjects != nil {
						app.collapsedProjects[pg.ID] = false
					}
					app.createNewThread(projIdx)
					app.notifySidebar()
				}
			})
		})

		if collapsed {
			return
		}

		ui.Column().Key("proj-threads-"+pg.ID).
			Style(s.Width(s.Fill), s.Gap(Space1), transitionDisclosureBody().attr()).
			Children(func() {
				if len(visibleThreads) == 0 && !hasQuery {
					ui.Row().Key("proj-empty-"+pg.ID).
						Style(s.Width(s.Fill), s.Padding(SpaceTight, Space2), s.Gap(SpaceTight), s.Align(s.Center)).
						Children(func() {
							ui.Text(m.SidebarProjectEmptyThreads()).
								Style(s.FontSize(11), s.SingleLine(true), s.MinWidth(0), s.TextColor(s.Palette.TextMuted), s.Grow(1)).
								TruncateMiddle()
						})
					return
				}
				for _, th := range visibleThreads {
					th := th
					app.renderT3ThreadRow(spec, th, active, false, true)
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
func projectBadgeTint(spec ThemeSpec, projectKey string) (bg, fg s.Color) {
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
func sidebarHarnessTint(spec ThemeSpec, _ protocol.HarnessKind) s.Color {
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
	wasClosed := !app.sidebarOpen
	app.sidebarOpen = true
	app.searchWasFocused = false
	app.vim.SetMode(vim.ModePicker)
	app.vim.SetContext(vim.CtxSidebar)
	app.notifyShell()
	app.notifySidebar()
	app.notifyVim()
	app.notifyOverlay()
	if app.searchHandle.Valid() {
		app.searchHandle.Focus()
	} else if wasClosed {
		app.postUI(func() {
			if app.vim.Mode() == vim.ModePicker && app.vim.Context() == vim.CtxSidebar && app.searchHandle.Valid() {
				app.searchHandle.Focus()
			}
		})
	}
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
	ensureString(&app.titleEditDraft).Set(th.Title)
	app.vim.SetMode(vim.ModeInsert)
	app.notifyTimeline()
	app.notifyVim()
	app.notifyShell()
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
	app.notifySidebar()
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
func (app *App) renderSidebarOverlapPill(spec ThemeSpec, th *threadItem) {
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
	ui.Text(badgeText).
		Key("overlap-badge-"+th.ID).
		Role(ui.RoleStatus).
		Label(a11yLabel).
		Tooltip(tip).
		Style(s.FontSize(10), s.FontWeight(s.Bold), s.SingleLine(true), s.NoShrink(true), s.TextColor(warnCol), s.Background(spec.Tokens.TrayBg), s.BorderWidth(1), s.BorderColor(spec.Tokens.HairlineBorder), s.Padding(1, Space1), s.Radius(RadiusSM))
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
