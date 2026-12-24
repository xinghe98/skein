package gui

import (
	"context"
	"fmt"
	"hash/fnv"
	"runtime"
	"slices"
	"strings"
	"time"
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
				tb := computeTitleBarClearance(c.TitleBar().Get())
				sidebarFocused := app.vimEnabled && app.vim.Mode() == vim.ModeNormal && app.vim.Context() == vim.CtxSidebar
				if app.usesInsetCardChrome(tb) {
					return insetPaneCardAttr(spec, tb, spec.Tokens.CardBg, sidebarFocused)
				}
				return s.Of(
					s.Background(spec.SidebarBg),
					s.Radius(0),
					s.BorderWidth(0, 1, 0, 0),
					s.BorderColor(paneFocusBorderColor(spec, sidebarFocused)),
				)
			}),
		)
	col = animatePanelSlideEnter(app.hasRenderedFrame, col, -10, 0)

	// Persistent drawer state on App so Ctrl+1..9 shortcut slots track visible drawers 1:1.
	if app.sidebarWorkingExpanded == nil {
		app.sidebarWorkingExpanded = ui.NewSignal(true)
	}
	if app.sidebarSettledExpanded == nil {
		app.sidebarSettledExpanded = ui.NewSignal(false)
	}
	workingExpanded := app.sidebarWorkingExpanded
	settledExpanded := app.sidebarSettledExpanded

	shortcutSlotsMemo := ui.NewMemoFunc(func() map[string]int {
		app.sidebarRev.Get()
		app.shellRev.Get()
		ensureString(&app.sidebarQuery).Get()
		workingExpanded.Get()
		settledExpanded.Get()
		return app.sidebarShortcutSlotMap()
	}, nil)

	rowHoverStyle := s.Dynamic(func() s.Attr {
		app.themeRev.Get()
		app.shellRev.Get()
		rowHover, _ := app.effectiveSidebarRowStateBg(app.currentTheme())
		return s.Of(s.Hover(s.Background(rowHover)), s.Pressed(s.Background(rowHover)))
	})

	col.Children(func() {
		// 1. Minimal Top Brand Header Bar (44px): [traffic lights] skein ... [panel-left]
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
					headerBorderW, headerBorderCol := paneFocusHeaderBorder(spec, sidebarFocused && !app.usesInsetCardChrome(tb))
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

				ui.Spacer()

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
			})

		// 2. Stacked Full-Width Navigation Action Rows: + New thread, Search (+ Picker), Open project
		pickerShortcut := "Ctrl+P"
		openProjShortcut := "Ctrl+O"
		settingsKeyHint := "Ctrl+,"
		if runtime.GOOS == "darwin" {
			pickerShortcut = "⌘P"
			openProjShortcut = "⌘O"
			settingsKeyHint = "⌘,"
		}

		ui.Column().Key("sidebar-nav-actions").
			Style(
				s.Width(s.Fill),
				s.Padding(SpaceTight, Space2),
				s.Gap(2),
			).
			Children(func() {
				// 2a. New thread row (anchored to Global New Session Project Picker popover)
				app.renderNewThreadProjectTriggerAndPopover(isCompact)

				// 2b. Search row (flat full-width nav row + inline clear + Picker shortcut trigger)
				searchBox := ui.Row().Key("sidebar-search-box").
					Group().
					Style(
						s.Width(s.Fill),
						s.Height(30),
						s.MinWidth(0),
						s.Align(s.Center),
						s.Gap(Space2),
						s.Padding(0, Space2),
						s.Radius(RadiusMD),
						s.BorderWidth(1),
						transitionInteractiveColors().attr(),
						s.Dynamic(func() s.Attr {
							app.themeRev.Get()
							app.shellRev.Get()
							spec := app.currentTheme()
							rowHover, _ := app.effectiveSidebarRowStateBg(spec)
							return s.Of(
								s.Background(spec.Transparent),
								s.BorderColor(spec.Transparent),
								s.Hover(s.Background(rowHover)),
								s.FocusWithin(
									s.Background(rowHover),
									s.BorderColor(s.Palette.Accent.Alpha(0.55)),
								),
							)
						}),
					)
				searchBox.Children(func() {
					ui.Icon(iconSearch).Style(
						s.Width(15),
						s.Height(15),
						s.NoShrink(true),
						s.TextColor(s.Palette.TextMuted),
						s.GroupHover(s.TextColor(s.Palette.Text)),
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
						Style(s.FontSize(13), s.Grow(1), s.MinWidth(0), s.Padding(0, 0))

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
						app.recordUserTyping(app.now())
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

					pickerBtn := ui.ButtonBase().Key("btn-open-picker").
						Group().
						Label(func() string {
							app.shellRev.Get()
							return app.msgs().SidebarPickerButton()
						}).
						Tooltip(func() string {
							app.shellRev.Get()
							return app.msgs().SidebarPickerButton() + " (" + pickerShortcut + ")"
						}).
						KeepFocus().
						Style(
							s.NoShrink(true),
							s.Radius(RadiusSM),
							s.Align(s.Center),
							s.Justify(s.Center),
							s.Cursor(s.CursorPointer),
							transitionInteractiveColors().attr(),
							s.Dynamic(func() s.Attr {
								app.themeRev.Get()
								app.shellRev.Get()
								rowHover, _ := app.effectiveSidebarRowStateBg(app.currentTheme())
								if isCompact() {
									return s.Of(s.Width(20), s.Height(20), s.Hover(s.Background(rowHover)), s.Pressed(s.Background(rowHover)))
								}
								return s.Of(s.Height(20), s.Padding(0, 3), s.Hover(s.Background(rowHover)), s.Pressed(s.Background(rowHover)))
							}),
						)
					pickerBtn.Children(func() {
						ui.Show(isCompact, func() {
							ui.Icon(iconListFilter).Style(
								s.Width(13),
								s.Height(13),
								s.TextColor(s.Palette.TextMuted),
								s.GroupHover(s.TextColor(s.Palette.Text)),
							)
						}, func() {
							ui.Text(pickerShortcut).Style(
								s.FontSize(11),
								s.SingleLine(true),
								s.NoShrink(true),
								s.TextColor(s.Palette.TextMuted.Alpha(0.65)),
								s.GroupHover(s.TextColor(s.Palette.Text)),
							)
						})
					})
					pickerBtn.OnClick(func() {
						_ = reg.Execute(vim.ActionPickerOpen, nil)
					})
				})

				// 2c. Open project row
				openProjBtn := ui.ButtonBase().Key("btn-sidebar-open-project").
					Group().
					Label(func() string {
						app.shellRev.Get()
						return app.msgs().SidebarOpenProject()
					}).
					Tooltip(func() string {
						app.shellRev.Get()
						return app.msgs().SidebarOpenProject() + " (" + openProjShortcut + ")"
					}).
					KeepFocus().
					Style(
						s.Width(s.Fill),
						s.Height(30),
						s.Padding(0, Space2),
						s.Gap(Space2),
						s.Radius(RadiusMD),
						s.Align(s.Center),
						s.Justify(s.Start),
						s.Cursor(s.CursorPointer),
						transitionInteractiveColors().attr(),
						rowHoverStyle,
					)
				openProjBtn.Children(func() {
					ui.Icon(iconFolderPlus).Style(
						s.Width(15),
						s.Height(15),
						s.NoShrink(true),
						s.TextColor(s.Palette.TextMuted),
						s.GroupHover(s.TextColor(s.Palette.Text)),
					)
					ui.Text(func() string {
						app.shellRev.Get()
						return app.msgs().SidebarOpenProject()
					}).Style(
						s.FontSize(13),
						s.FontWeight(GeneratedMetrics().Typography.VFWeightMedium),
						s.SingleLine(true),
						s.MinWidth(0),
						s.Grow(1),
						s.TextColor(s.Palette.Text),
					).TruncateMiddle()
					ui.Show(func() bool { return !isCompact() }, func() {
						ui.Text(openProjShortcut).Style(
							s.FontSize(11),
							s.SingleLine(true),
							s.NoShrink(true),
							s.TextColor(s.Palette.TextMuted.Alpha(0.65)),
						)
					})
				})
				openProjBtn.OnClick(func() {
					_ = reg.Execute(actionProjectOpenModal, nil)
				})
			})

		// 2.5. Top-Level Connected Hosts Status & Expandable Filter Panel
		ui.Show(func() bool {
			app.sidebarRev.Get()
			app.shellRev.Get()
			return len(app.sidebarHostScopeEntries()) >= 1
		}, func() {
			app.renderSidebarHostStatusPanel(isCompact)
		})

		// 3. Quiet Section Header (Projects) + Group/Sort Popover Trigger
		ui.Row().Key("sidebar-section-bar").
			Style(
				s.Width(s.Fill),
				s.Align(s.Center),
				s.Gap(Space1),
				s.Dynamic(func() s.Attr {
					app.sidebarRev.Get()
					app.shellRev.Get()
					if len(app.sidebarHostScopeEntries()) >= 1 {
						return s.Padding(SpaceHair, Space2, SpaceHair, Space3)
					}
					return s.Padding(SpaceSnug, Space2, Space1, Space3)
				}),
			).
			Children(func() {
				ui.Text(func() string {
					app.shellRev.Get()
					return app.msgs().SettingsPageProjects()
				}).Style(
					s.FontSize(11),
					s.FontWeight(500),
					s.SingleLine(true),
					s.MinWidth(0),
					s.TextColor(s.Palette.TextMuted),
				).TruncateMiddle()

				ui.Spacer()
				app.renderSidebarPeekBadge(isCompact)
				app.renderSidebarGroupMenuTriggerAndPopover(isCompact)
			})

		renderEmptyThreadsCue := func() {
			ui.Column().Key("sidebar-empty-threads").
				Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Padding(Space5, SpaceSnug), s.Gap(Space2)).
				Children(func() {
					ui.Text(func() string {
						app.shellRev.Get()
						app.themeRev.Get()
						return app.msgs().SidebarProjectEmptyThreads()
					}).
						Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
					ui.Button(func() string {
						app.shellRev.Get()
						app.themeRev.Get()
						return "+ " + app.msgs().SidebarNewThread()
					}).Key("btn-sidebar-empty-new-thread").
						KeepFocus().
						Disabled(func() bool {
							app.sidebarRev.Get()
							app.shellRev.Get()
							return app.sessionCreateInFlight
						}).
						Style(s.Padding(4, SpaceSnug), s.Radius(RadiusMD)).
						OnClick(func() {
							if !app.sessionCreateInFlight {
								projIdx := app.activeProjectIndex()
								if eff := app.effectiveSidebarHostFilter(); eff != "" {
									if projIdx < 0 || projIdx >= len(app.projects) || app.projects[projIdx] == nil || !app.matchesSidebarHostFilter(app.projects[projIdx].HostID) {
										for i, pg := range app.projects {
											if pg != nil && app.matchesSidebarHostFilter(pg.HostID) {
												projIdx = i
												break
											}
										}
									}
								}
								app.createNewThread(projIdx)
							}
						})
				})
		}

		// 3. Main Scrollable Thread List (5 classification modes + top-level host scoping)
		type sidebarStageKey struct {
			emptyProjects     bool
			emptyHostProjects bool
			emptySearch       bool
			viewMode          client.SidebarGroupMode
			hostFilter        string
			multiHost         bool
		}
		ui.ScrollView().Key("sidebar-scroll").Style(s.Grow(1), s.Width(s.Fill), s.Padding(Space1, Space2)).Children(func() {
			ui.DynamicOn(func() sidebarStageKey {
				app.sidebarRev.Get()
				app.shellRev.Get()
				hasQuery := strings.TrimSpace(ensureString(&app.sidebarQuery).Get()) != ""
				entries := app.sidebarHostScopeEntries()
				effHostFilter := client.NormalizeSidebarHostFilter(app.sidebarHostFilter, entries)
				emptyHostProj := false
				if len(app.projects) > 0 && effHostFilter != "" {
					hasMatchingProj := false
					for _, pg := range app.projects {
						if pg != nil && normalizeSidebarHostID(pg.HostID) == effHostFilter {
							hasMatchingProj = true
							break
						}
					}
					emptyHostProj = !hasMatchingProj
				}
				return sidebarStageKey{
					emptyProjects:     len(app.projects) == 0,
					emptyHostProjects: emptyHostProj,
					emptySearch:       hasQuery && len(app.flatThreads) == 0 && len(app.visibleProjectNewDraftIDs()) == 0,
					viewMode:          client.NormalizeSidebarGroupMode(app.sidebarView),
					hostFilter:        effHostFilter,
					multiHost:         len(entries) >= 2,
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
						Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Padding(20, Space2), s.Gap(Space3)).
						Children(func() {
							renderMascotIfRoom(mascotEmpty, mascotPanelHeightDp, mascotPanelMinHeightDp)
							ui.Text(func() string {
								app.shellRev.Get()
								return app.msgs().SidebarSearchEmpty(ensureString(&app.sidebarQuery).Get())
							}).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
						})
					return
				}
				if stage.emptyHostProjects {
					targetHostID := stage.hostFilter
					ui.Column().Key("sidebar-host-empty-projects").
						Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Padding(Space5, SpaceSnug), s.Gap(SpaceSnug)).
						Children(func() {
							ui.Text(func() string {
								app.shellRev.Get()
								return app.msgs().SidebarHostEmptyProjects()
							}).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
							ui.Button(func() string {
								app.shellRev.Get()
								return "+ " + app.msgs().EmptyLandingOpenBtn()
							}).Key("btn-sidebar-host-empty-open").
								KeepFocus().Style(s.Padding(5, SpaceSnug)).
								OnClick(func() {
									app.openProjectModalForHost(targetHostID)
								})
						})
					return
				}

				gap := Space2
				if stage.viewMode == client.SidebarGroupProjects {
					if stage.multiHost && stage.hostFilter == "" {
						gap = Space1
					} else {
						gap = SpaceSnug
					}
				} else if stage.viewMode == client.SidebarGroupAttention || stage.viewMode == client.SidebarGroupRecent {
					gap = Space1
				}
				ui.Column().Key("sidebar-view-"+string(stage.viewMode)).
					Style(s.Width(s.Fill), s.Gap(gap), transitionViewCrossfade().attr()).
					Children(func() {
						switch stage.viewMode {
						case client.SidebarGroupProjects:
							ui.Show(func() bool {
								app.sidebarRev.Get()
								app.shellRev.Get()
								ensureString(&app.sidebarQuery).Get()
								for _, th := range app.collectSidebarMatchedThreads() {
									if th != nil && th.Pinned {
										return true
									}
								}
								return false
							}, func() {
								app.renderSidebarCollapsibleGroupByKey(client.SidebarGroupProjects, client.SidebarGroupKindPinned, shortcutSlotsMemo)
							})
							if stage.multiHost && stage.hostFilter == "" {
								ui.For(func() []string {
									app.sidebarRev.Get()
									app.shellRev.Get()
									rawQuery := ensureString(&app.sidebarQuery).Get()
									hasQuery := strings.TrimSpace(rawQuery) != ""
									entries := app.sidebarHostScopeEntries()
									ids := make([]string, 0, len(entries))
									for _, entry := range entries {
										if hasQuery {
											hasMatch := false
											for _, pg := range app.projects {
												if pg == nil || normalizeSidebarHostID(pg.HostID) != entry.HostID {
													continue
												}
												for _, th := range pg.Threads {
													if th != nil && !th.Pinned && app.indexOfThread(th.ID) >= 0 {
														hasMatch = true
														break
													}
												}
												if hasMatch || app.projectNewDraftMatchesQuery(pg.ID, rawQuery) {
													hasMatch = true
													break
												}
											}
											if !hasMatch {
												continue
											}
										}
										ids = append(ids, entry.HostID)
									}
									return ids
								}, func(id string) string {
									return id
								}, func(hostID string) {
									app.renderSidebarHostProjectSection(hostID, shortcutSlotsMemo)
								})
							} else {
								ui.For(func() []string {
									app.sidebarRev.Get()
									app.shellRev.Get()
									rawQuery := ensureString(&app.sidebarQuery).Get()
									hasQuery := strings.TrimSpace(rawQuery) != ""
									ids := make([]string, 0, len(app.projects))
									seen := make(map[string]bool, len(app.projects))
									for _, pg := range app.projects {
										if pg == nil || seen[pg.ID] || !app.matchesSidebarHostFilter(pg.HostID) {
											continue
										}
										if hasQuery {
											hasMatch := false
											for _, th := range pg.Threads {
												if th != nil && !th.Pinned && app.indexOfThread(th.ID) >= 0 {
													hasMatch = true
													break
												}
											}
											if !hasMatch && !app.projectNewDraftMatchesQuery(pg.ID, rawQuery) {
												continue
											}
										}
										seen[pg.ID] = true
										ids = append(ids, pg.ID)
									}
									return ids
								}, func(id string) string {
									return id
								}, func(projID string) {
									app.renderProjectGroupByID(projID, shortcutSlotsMemo)
								})
							}

						case client.SidebarGroupStatus, client.SidebarGroupHarness:
							mode := stage.viewMode
							app.renderSidebarDraftsSection()
							ui.Show(func() bool {
								app.sidebarRev.Get()
								app.shellRev.Get()
								ensureString(&app.sidebarQuery).Get()
								return len(app.collectSidebarMatchedThreads()) == 0 && len(app.visibleProjectNewDraftIDs()) == 0
							}, func() {
								renderEmptyThreadsCue()
							}, func() {
								ui.For(func() []string {
									app.sidebarRev.Get()
									app.shellRev.Get()
									ensureString(&app.sidebarQuery).Get()
									groups := app.buildSidebarGroupsForMode(mode)
									keys := make([]string, len(groups))
									for i, g := range groups {
										keys[i] = g.CollapseKey
									}
									return keys
								}, func(k string) string {
									return k
								}, func(collapseKey string) {
									app.renderSidebarCollapsibleGroupByKey(mode, collapseKey, shortcutSlotsMemo)
								})
							})

						case client.SidebarGroupAttention:
							app.renderSidebarDraftsSection()
							ui.Show(func() bool {
								app.sidebarRev.Get()
								app.shellRev.Get()
								ensureString(&app.sidebarQuery).Get()
								return len(app.flatThreads) == 0 && len(app.visibleProjectNewDraftIDs()) == 0
							}, func() {
								renderEmptyThreadsCue()
							}, func() {
								attentionMainThreads := func() []*threadItem {
									hasQuery := strings.TrimSpace(ensureString(&app.sidebarQuery).Peek()) != ""
									if hasQuery {
										return app.flatThreads
									}
									_, mainThreads, _ := classifySidebarThreads(app, app.flatThreads)
									return mainThreads
								}
								ui.For(func() []string {
									app.sidebarRev.Get()
									app.shellRev.Get()
									ensureString(&app.sidebarQuery).Get()
									return threadIDsOf(attentionMainThreads())
								}, func(id string) string {
									return id
								}, func(threadID string) {
									app.renderThreadRowByID(threadID, false, false, shortcutSlotsMemo, sidebarTreeLineSpec{
										enabled: false,
										metaFn: func() client.SidebarTreeRowMeta {
											if meta, ok := buildThreadTreeMeta(attentionMainThreads())[threadID]; ok {
												return meta
											}
											return client.SidebarTreeRowMeta{IsLastBranch: true}
										},
									})
								})
							})

						case client.SidebarGroupRecent:
							app.renderSidebarDraftsSection()
							ui.Show(func() bool {
								app.sidebarRev.Get()
								app.shellRev.Get()
								ensureString(&app.sidebarQuery).Get()
								return len(app.flatThreads) == 0 && len(app.visibleProjectNewDraftIDs()) == 0
							}, func() {
								renderEmptyThreadsCue()
							}, func() {
								ui.For(func() []string {
									app.sidebarRev.Get()
									app.shellRev.Get()
									ensureString(&app.sidebarQuery).Get()
									return threadIDsOf(app.flatThreads)
								}, func(id string) string {
									return id
								}, func(threadID string) {
									app.renderThreadRowByID(threadID, false, false, shortcutSlotsMemo, sidebarTreeLineSpec{
										enabled: false,
										metaFn: func() client.SidebarTreeRowMeta {
											if meta, ok := buildThreadTreeMeta(app.flatThreads)[threadID]; ok {
												return meta
											}
											return client.SidebarTreeRowMeta{IsLastBranch: true}
										},
									})
								})
							})
						}
					})
			})
		})

		// 4. Bottom Pinned Collapsible Working & Settled Summary Sections (Attention Inbox only)
		showBottomSections := func() bool {
			app.sidebarRev.Get()
			app.shellRev.Get()
			hasQuery := strings.TrimSpace(ensureString(&app.sidebarQuery).Get()) != ""
			viewMode := client.NormalizeSidebarGroupMode(app.sidebarView)
			if len(app.projects) == 0 || hasQuery || viewMode != client.SidebarGroupAttention {
				return false
			}
			workingThreads, _, settledThreads := classifySidebarThreads(app, app.flatThreads)
			return app.countNeedsAttentionThreads() > 0 || len(workingThreads) > 0 || len(settledThreads) > 0
		}

		ui.Show(showBottomSections, func() {
			workingCountFn := func() int {
				app.sidebarRev.Get()
				app.shellRev.Get()
				workingThreads, _, _ := classifySidebarThreads(app, app.flatThreads)
				return len(workingThreads)
			}
			settledCountFn := func() int {
				app.sidebarRev.Get()
				app.shellRev.Get()
				_, _, settledThreads := classifySidebarThreads(app, app.flatThreads)
				return len(settledThreads)
			}
			needsYouCountFn := func() int {
				app.sidebarRev.Get()
				app.shellRev.Get()
				return app.countNeedsAttentionThreads()
			}

			ui.Column().Key("sidebar-bottom-sections").
				Style(
					s.Width(s.Fill),
					s.Padding(SpaceTight, SpaceTight),
					s.Gap(Space1),
					s.BorderColor(func() s.Color {
						app.themeRev.Get()
						return app.currentTheme().Tokens.HairlineBorder
					}),
					s.BorderWidth(1, 0, 0, 0),
				).
				Children(func() {
					ui.Show(func() bool { return workingCountFn() > 0 }, func() {
						renderSidebarSectionHeader(
							rowHoverStyle,
							"btn-sidebar-working-toggle",
							func() string {
								app.shellRev.Get()
								app.themeRev.Get()
								return app.msgs().SidebarSectionWorking()
							},
							workingCountFn,
							workingExpanded,
							func() {
								workingExpanded.Set(!workingExpanded.Peek())
								app.notifySidebar()
							},
							func() { app.renderSidebarNeedsYouCount(rowHoverStyle, needsYouCountFn) },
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
											ui.For(func() []string {
												app.sidebarRev.Get()
												app.shellRev.Get()
												workingThreads, _, _ := classifySidebarThreads(app, app.flatThreads)
												return threadIDsOf(workingThreads)
											}, func(id string) string {
												return id
											}, func(threadID string) {
												app.renderThreadRowByID(threadID, true, false, shortcutSlotsMemo, sidebarTreeLineSpec{
													enabled: false,
													metaFn: func() client.SidebarTreeRowMeta {
														workingThreads, _, _ := classifySidebarThreads(app, app.flatThreads)
														if meta, ok := buildThreadTreeMeta(workingThreads)[threadID]; ok {
															return meta
														}
														return client.SidebarTreeRowMeta{IsLastBranch: true}
													},
												})
											})
										})
								})
						})
					}, func() {
						ui.Show(func() bool { return needsYouCountFn() > 0 }, func() {
							ui.Row().Key("sidebar-needs-you-row").Style(s.Width(s.Fill), s.Padding(0, Space1), s.Align(s.Center)).Children(func() {
								ui.Spacer()
								app.renderSidebarNeedsYouCount(rowHoverStyle, needsYouCountFn)
							})
						})
					})

					ui.Show(func() bool { return settledCountFn() > 0 }, func() {
						renderSidebarSectionHeader(
							rowHoverStyle,
							"btn-sidebar-settled-toggle",
							func() string {
								app.shellRev.Get()
								app.themeRev.Get()
								return app.msgs().SidebarSectionSettled()
							},
							settledCountFn,
							settledExpanded,
							func() {
								settledExpanded.Set(!settledExpanded.Peek())
								app.notifySidebar()
							},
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
											ui.For(func() []string {
												app.sidebarRev.Get()
												app.shellRev.Get()
												_, _, settledThreads := classifySidebarThreads(app, app.flatThreads)
												return threadIDsOf(settledThreads)
											}, func(id string) string {
												return id
											}, func(threadID string) {
												app.renderSettledCompactRowByID(threadID, shortcutSlotsMemo, sidebarTreeLineSpec{
													enabled: false,
													metaFn: func() client.SidebarTreeRowMeta {
														_, _, settledThreads := classifySidebarThreads(app, app.flatThreads)
														if meta, ok := buildThreadTreeMeta(settledThreads)[threadID]; ok {
															return meta
														}
														return client.SidebarTreeRowMeta{IsLastBranch: true}
													},
												})
											})
										})
								})
						})
					})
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
							rowHover, _ := app.effectiveSidebarRowStateBg(app.currentTheme())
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

				usageBtn := ui.ButtonBase().Key("btn-sidebar-usage").
					Group().
					Label(func() string {
						app.shellRev.Get()
						return app.msgs().SidebarUsage()
					}).
					Tooltip(func() string {
						app.shellRev.Get()
						return app.msgs().SidebarUsage()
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
				usageBtn.Children(func() {
					ui.Icon(iconBarChart3).Style(
						s.Width(16),
						s.Height(16),
						s.TextColor(s.Palette.TextMuted),
						s.GroupHover(s.TextColor(s.Palette.Text)),
					)
				})
				usageBtn.OnClick(func() {
					_ = reg.Execute(actionUsageOpen, nil)
				})

				archivedBtn := ui.ButtonBase().Key("btn-sidebar-archived").
					Group().
					Label(func() string {
						app.shellRev.Get()
						return app.msgs().ArchivedSessionsEntryTooltip()
					}).
					Tooltip(func() string {
						app.shellRev.Get()
						return app.msgs().ArchivedSessionsEntryTooltip()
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
				archivedBtn.Children(func() {
					ui.Icon(iconArchive).Style(
						s.Width(16),
						s.Height(16),
						s.TextColor(s.Palette.TextMuted),
						s.GroupHover(s.TextColor(s.Palette.Text)),
					)
				})
				archivedBtn.OnClick(func() {
					_ = reg.Execute(actionArchivedOpen, nil)
				})

				ui.Spacer()
			})
	})
}

func (app *App) renderSidebarHostStatusPanel(_ func() bool) {
	hostPanelOpen := ensureBool(&app.sidebarHostPanelOpen)
	reg := app.vim.Registry()

	isConnectingOrSyncing := func(hs client.HostState) bool {
		switch hs.Phase {
		case client.PhaseConnectingLocal,
			client.PhaseConnectingSSH,
			client.PhaseConnectingWSS,
			client.PhaseFallbackRelay,
			client.PhaseSyncingSeq:
			return true
		default:
			return false
		}
	}

	buildHostLookup := func() map[string]client.HostState {
		out := make(map[string]client.HostState, len(app.hosts))
		for _, hs := range app.hosts {
			if strings.TrimSpace(hs.Host.ID) == "" {
				continue
			}
			out[normalizeSidebarHostID(hs.Host.ID)] = hs
		}
		return out
	}

	isEntryLive := func(e client.SidebarHostScopeEntry, hs *client.HostState) bool {
		if hs != nil {
			return hs.Phase == client.PhaseLive || hs.Host.Connected
		}
		if len(app.hosts) == 0 {
			return e.Connected || e.IsLocal
		}
		return e.Connected
	}

	type hostStatusSummary struct {
		text       string
		connecting bool
		liveCount  int
		totalCount int
	}

	computeSummary := func() hostStatusSummary {
		entries := app.sidebarHostScopeEntries()
		total := len(entries)
		m := app.msgs()
		if total == 0 {
			return hostStatusSummary{text: m.SidebarHostConnecting()}
		}
		hostsMap := buildHostLookup()
		liveCount := 0
		var connectingHS *client.HostState
		var connectingName string
		for _, e := range entries {
			var hsPtr *client.HostState
			if hs, ok := hostsMap[e.HostID]; ok {
				hsCopy := hs
				hsPtr = &hsCopy
			}
			if hsPtr != nil && isConnectingOrSyncing(*hsPtr) && connectingHS == nil {
				connectingHS = hsPtr
				connectingName = app.localizedHostDisplayName(e)
			}
			if isEntryLive(e, hsPtr) {
				liveCount++
			}
		}
		if connectingHS != nil {
			txt := m.SidebarHostConnecting()
			if strings.TrimSpace(connectingName) != "" {
				txt = m.SidebarHostConnectingNamed(connectingName)
			}
			if pct, ok := client.SyncProgressPercent(connectingHS.SyncLocalSeq, connectingHS.SyncTargetSeq); connectingHS.Phase == client.PhaseSyncingSeq && ok {
				txt += fmt.Sprintf(" · %d%%", pct)
			}
			return hostStatusSummary{
				text:       txt,
				connecting: true,
				liveCount:  liveCount,
				totalCount: total,
			}
		}
		if liveCount == 1 && total == 1 {
			return hostStatusSummary{
				text:       m.SidebarHostOnlineNamed(app.localizedHostDisplayName(entries[0])),
				liveCount:  liveCount,
				totalCount: total,
			}
		}
		if liveCount > 0 {
			return hostStatusSummary{
				text:       m.SidebarHostOnlineCount(liveCount, total),
				liveCount:  liveCount,
				totalCount: total,
			}
		}
		return hostStatusSummary{
			text:       m.SidebarHostOfflineNamed(app.localizedHostDisplayName(entries[0])),
			liveCount:  0,
			totalCount: total,
		}
	}

	rowHoverStyle := s.Dynamic(func() s.Attr {
		app.themeRev.Get()
		app.shellRev.Get()
		rowHover, _ := app.effectiveSidebarRowStateBg(app.currentTheme())
		return s.Of(s.Hover(s.Background(rowHover)), s.Pressed(s.Background(rowHover)))
	})

	ui.Column().Key("sidebar-host-status-section").
		Style(
			s.Width(s.Fill),
			s.Padding(SpaceHair, Space2, 0, Space2),
			s.Gap(Space1),
		).
		Children(func() {
			// Collapsed Trigger Bar
			triggerBtn := ui.ButtonBase().Key("btn-sidebar-host-status").
				Group().
				Role(ui.RoleButton).
				Label(func() string {
					app.sidebarRev.Get()
					app.shellRev.Get()
					return computeSummary().text
				}).
				Tooltip(func() string {
					app.shellRev.Get()
					return app.msgs().SidebarHostToggleDetails()
				}).
				KeepFocus().
				TabStop(false).
				Style(
					s.Width(s.Fill),
					s.Height(28),
					s.Padding(0, Space2),
					s.Gap(SpaceTight),
					s.Radius(RadiusMD),
					s.Align(s.Center),
					s.Justify(s.Start),
					s.Cursor(s.CursorPointer),
					s.BorderWidth(1),
					transitionInteractiveColors().attr(),
					s.Dynamic(func() s.Attr {
						app.themeRev.Get()
						app.shellRev.Get()
						spec := app.currentTheme()
						rowHover, _ := app.effectiveSidebarRowStateBg(spec)
						borderCol := spec.Tokens.HairlineBorder
						if hostPanelOpen.Get() {
							borderCol = spec.UI.Accent.Alpha(0.38)
						}
						return s.Of(
							s.Background(spec.Tokens.TrayBg),
							s.BorderColor(borderCol),
							s.Hover(s.Background(rowHover)),
							s.Pressed(s.Background(rowHover)),
						)
					}),
				)
			triggerBtn.Children(func() {
				ui.Box().Style(
					s.Width(6),
					s.Height(6),
					s.NoShrink(true),
					s.Radius(RadiusPill),
					s.Background(func() s.Color {
						app.sidebarRev.Get()
						app.shellRev.Get()
						app.themeRev.Get()
						spec := app.currentTheme()
						sum := computeSummary()
						if sum.connecting {
							return spec.Tokens.StatusApproval
						}
						if sum.liveCount > 0 {
							return spec.Tokens.StatusDone
						}
						return s.Palette.TextMuted.Alpha(0.55)
					}),
				)

				ui.Text(func() string {
					app.sidebarRev.Get()
					app.shellRev.Get()
					return computeSummary().text
				}).Style(
					s.FontSize(11.5),
					s.FontWeight(500),
					s.SingleLine(true),
					s.Grow(1),
					s.MinWidth(0),
					s.TextColor(s.Palette.Text),
				).TruncateMiddle()

				ui.Show(func() bool {
					app.sidebarRev.Get()
					app.shellRev.Get()
					return len(app.sidebarHostScopeEntries()) >= 2 && app.effectiveSidebarHostFilter() != ""
				}, func() {
					ui.Row().Key("sidebar-host-active-filter-chip").
						Style(
							s.NoShrink(true),
							s.Align(s.Center),
							s.Radius(RadiusPill),
							s.Padding(1, 5),
							s.BorderWidth(1),
							s.Dynamic(func() s.Attr {
								app.themeRev.Get()
								spec := app.currentTheme()
								return s.Of(
									s.Background(spec.Tokens.MenuSelectedBg),
									s.BorderColor(spec.UI.Accent.Alpha(0.38)),
								)
							}),
						).
						Children(func() {
							ui.Text(func() string {
								app.sidebarRev.Get()
								app.shellRev.Get()
								eff := app.effectiveSidebarHostFilter()
								for _, e := range app.sidebarHostScopeEntries() {
									if e.HostID == eff {
										return app.localizedHostDisplayName(e)
									}
								}
								return eff
							}).Style(
								s.FontSize(10),
								s.FontWeight(600),
								s.SingleLine(true),
								s.MinWidth(0),
								s.MaxWidth(84),
								s.TextColor(s.Palette.Text),
							).TruncateMiddle()
						})
				})

				ui.Text(func() string {
					if hostPanelOpen.Get() {
						return "▴"
					}
					return "▾"
				}).Style(
					s.FontSize(10),
					s.SingleLine(true),
					s.NoShrink(true),
					s.TextColor(s.Palette.TextMuted),
					s.GroupHover(s.TextColor(s.Palette.Text)),
				)
			})
			triggerBtn.OnClick(func() {
				hostPanelOpen.Set(!hostPanelOpen.Peek())
				app.notifySidebar()
			})

			// Expanded Inline Details & Scope Panel
			ui.Show(hostPanelOpen, func() {
				ui.Column().Key("sidebar-host-details-panel").
					Style(
						s.Width(s.Fill),
						s.Radius(RadiusLG),
						s.BorderWidth(1),
						s.Padding(Space1),
						s.Gap(Space1),
						transitionDisclosureBody().attr(),
						s.Dynamic(func() s.Attr {
							app.themeRev.Get()
							spec := app.currentTheme()
							return s.Of(
								s.BorderColor(spec.Tokens.HairlineBorder),
								s.Background(spec.Tokens.CardBg),
							)
						}),
					).
					Children(func() {
						ui.ScrollView().Key("sidebar-host-details-scroll").
							Style(s.MaxHeight(s.Px(260)), s.Width(s.Fill)).
							Children(func() {
								ui.Column().Key("sidebar-host-details-list").
									Style(s.Width(s.Fill), s.Gap(SpaceHair)).
									Children(func() {
										// 1. Multi-host filter section caption + "All Hosts" row (only when >= 2 hosts)
										ui.Show(func() bool {
											app.sidebarRev.Get()
											app.shellRev.Get()
											return len(app.sidebarHostScopeEntries()) >= 2
										}, func() {
											ui.Text(func() string {
												app.shellRev.Get()
												return app.msgs().SidebarHostScopeLabel()
											}).Style(
												s.FontSize(10),
												s.FontWeight(600),
												s.SingleLine(true),
												s.TextColor(s.Palette.TextMuted),
												s.Padding(SpaceHair, Space2),
											)

											isAllSelected := func() bool {
												app.sidebarRev.Get()
												app.shellRev.Get()
												return app.effectiveSidebarHostFilter() == ""
											}
											allBtn := ui.ButtonBase().Key("btn-sidebar-host-all").
												Group().
												Role(ui.RoleButton).
												Label(func() string {
													app.shellRev.Get()
													return app.msgs().SidebarHostScopeAll()
												}).
												Checked(isAllSelected).
												KeepFocus().
												TabStop(false).
												Style(
													s.Width(s.Fill),
													s.Padding(SpaceTight, Space2),
													s.Gap(Space2),
													s.Radius(RadiusMD),
													s.Align(s.Center),
													s.Justify(s.Start),
													s.Cursor(s.CursorPointer),
													transitionInteractiveColors().attr(),
													s.Dynamic(func() s.Attr {
														app.themeRev.Get()
														app.shellRev.Get()
														app.sidebarRev.Get()
														spec := app.currentTheme()
														rowHover, _ := app.effectiveSidebarRowStateBg(spec)
														if isAllSelected() {
															return s.Of(
																s.Background(spec.Tokens.MenuSelectedBg),
																s.Hover(s.Background(spec.Tokens.MenuSelectedBg)),
															)
														}
														return s.Of(
															s.Background(spec.Transparent),
															s.Hover(s.Background(rowHover)),
															s.Pressed(s.Background(rowHover)),
														)
													}),
												)
											allBtn.Children(func() {
												ui.Icon(iconMonitorSmartphone).Style(
													s.Width(13),
													s.Height(13),
													s.NoShrink(true),
													s.Dynamic(func() s.Attr {
														app.sidebarRev.Get()
														app.shellRev.Get()
														if isAllSelected() {
															return s.TextColor(s.Palette.Accent)
														}
														return s.TextColor(s.Palette.TextMuted)
													}),
												)
												ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
													ui.Text(func() string {
														app.shellRev.Get()
														return app.msgs().SidebarHostScopeAll()
													}).Style(
														s.FontSize(11.5),
														s.SingleLine(true),
														s.MinWidth(0),
														s.TextColor(s.Palette.Text),
														s.Dynamic(func() s.Attr {
															app.sidebarRev.Get()
															app.shellRev.Get()
															if isAllSelected() {
																return s.FontWeight(600)
															}
															return s.FontWeight(500)
														}),
													).TruncateMiddle()
													ui.Text(func() string {
														app.sidebarRev.Get()
														app.shellRev.Get()
														totalProjects, totalSessions := 0, 0
														for _, e := range app.sidebarHostScopeEntries() {
															totalProjects += e.ProjectCount
															totalSessions += e.SessionCount
														}
														return app.msgs().SidebarHostCountsSummary(totalProjects, totalSessions)
													}).Style(
														s.FontSize(10),
														s.SingleLine(true),
														s.MinWidth(0),
														s.TextColor(s.Palette.TextMuted),
													).TruncateMiddle()
												})
												ui.Show(isAllSelected, func() {
													ui.Text("✓").Style(
														s.FontSize(11),
														s.FontWeight(600),
														s.NoShrink(true),
														s.TextColor(s.Palette.Accent),
													)
												})
											})
											allBtn.OnClick(func() {
												app.SetSidebarHostFilter("")
												hostPanelOpen.Set(false)
												app.notifySidebar()
											})

											ui.Box().Style(
												s.Width(s.Fill),
												s.Height(1),
												s.Margin(SpaceHair, 0),
												s.Background(func() s.Color {
													app.themeRev.Get()
													return app.currentTheme().Tokens.HairlineBorder
												}),
											)
										})

										// 2. Host detail rows
										ui.For(func() []string {
											app.sidebarRev.Get()
											app.shellRev.Get()
											entries := app.sidebarHostScopeEntries()
											ids := make([]string, len(entries))
											for i, e := range entries {
												ids[i] = e.HostID
											}
											return ids
										}, func(id string) string {
											return id
										}, func(hostID string) {
											resolveEntry := func() (client.SidebarHostScopeEntry, bool) {
												for _, e := range app.sidebarHostScopeEntries() {
													if e.HostID == hostID {
														return e, true
													}
												}
												return client.SidebarHostScopeEntry{}, false
											}
											resolveHostState := func() (client.HostState, bool) {
												hs, ok := buildHostLookup()[hostID]
												return hs, ok
											}
											hasMultipleHosts := func() bool {
												return len(app.sidebarHostScopeEntries()) >= 2
											}
											isSelected := func() bool {
												app.sidebarRev.Get()
												app.shellRev.Get()
												return hasMultipleHosts() && app.effectiveSidebarHostFilter() == hostID
											}

											ui.Row().Key("sidebar-host-row-"+hostID).
												Style(s.Width(s.Fill), s.MinWidth(0), s.Align(s.Center), s.Gap(Space1)).
												Children(func() {
													btn := ui.ButtonBase().Key("btn-sidebar-host-"+hostID).
														Group().
														Role(ui.RoleButton).
														Label(func() string {
															app.sidebarRev.Get()
															app.shellRev.Get()
															if e, ok := resolveEntry(); ok {
																return app.localizedHostDisplayName(e)
															}
															return hostID
														}).
														Checked(isSelected).
														KeepFocus().
														TabStop(false).
														Style(
															s.Grow(1),
															s.MinWidth(0),
															s.Padding(SpaceTight, Space2),
															s.Gap(Space2),
															s.Radius(RadiusMD),
															s.Align(s.Center),
															s.Justify(s.Start),
															transitionInteractiveColors().attr(),
															s.Dynamic(func() s.Attr {
																app.themeRev.Get()
																app.shellRev.Get()
																app.sidebarRev.Get()
																spec := app.currentTheme()
																rowHover, _ := app.effectiveSidebarRowStateBg(spec)
																if isSelected() {
																	return s.Of(
																		s.Cursor(s.CursorPointer),
																		s.Background(spec.Tokens.MenuSelectedBg),
																		s.Hover(s.Background(spec.Tokens.MenuSelectedBg)),
																	)
																}
																if hasMultipleHosts() {
																	return s.Of(
																		s.Cursor(s.CursorPointer),
																		s.Background(spec.Transparent),
																		s.Hover(s.Background(rowHover)),
																		s.Pressed(s.Background(rowHover)),
																	)
																}
																return s.Of(s.Background(spec.Transparent))
															}),
														)
													btn.Children(func() {
														ui.Box().Style(
															s.Width(6),
															s.Height(6),
															s.NoShrink(true),
															s.Radius(RadiusPill),
															s.Background(func() s.Color {
																app.sidebarRev.Get()
																app.shellRev.Get()
																app.themeRev.Get()
																spec := app.currentTheme()
																e, ok := resolveEntry()
																var hsPtr *client.HostState
																if hs, hasHS := resolveHostState(); hasHS {
																	hsCopy := hs
																	hsPtr = &hsCopy
																}
																if hsPtr != nil && isConnectingOrSyncing(*hsPtr) {
																	return spec.Tokens.StatusApproval
																}
																if ok && isEntryLive(e, hsPtr) {
																	return spec.Tokens.StatusDone
																}
																return s.Palette.TextMuted.Alpha(0.55)
															}),
														)

														ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
															// Line 1: Host Name + Transport Badge
															ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(Space1)).Children(func() {
																ui.Text(func() string {
																	app.sidebarRev.Get()
																	app.shellRev.Get()
																	if e, ok := resolveEntry(); ok {
																		return app.localizedHostDisplayName(e)
																	}
																	return hostID
																}).Style(
																	s.FontSize(11.5),
																	s.SingleLine(true),
																	s.MinWidth(0),
																	s.TextColor(s.Palette.Text),
																	s.Dynamic(func() s.Attr {
																		app.sidebarRev.Get()
																		app.shellRev.Get()
																		if isSelected() || !hasMultipleHosts() {
																			return s.FontWeight(600)
																		}
																		return s.FontWeight(500)
																	}),
																).TruncateMiddle()

																ui.Show(func() bool {
																	app.sidebarRev.Get()
																	app.shellRev.Get()
																	e, ok := resolveEntry()
																	return ok && formatHostTransportBadge(e.Transport) != ""
																}, func() {
																	ui.Text(func() string {
																		app.sidebarRev.Get()
																		app.shellRev.Get()
																		if e, ok := resolveEntry(); ok {
																			return formatHostTransportBadge(e.Transport)
																		}
																		return ""
																	}).Style(
																		s.FontSize(9),
																		s.FontWeight(500),
																		s.SingleLine(true),
																		s.NoShrink(true),
																		s.TextColor(s.Palette.TextMuted),
																		s.Padding(1, Space1),
																		s.Radius(RadiusSM),
																		s.Dynamic(func() s.Attr {
																			app.themeRev.Get()
																			spec := app.currentTheme()
																			return s.Of(
																				s.Background(spec.Tokens.TrayBg),
																				s.BorderWidth(1),
																				s.BorderColor(spec.Tokens.HairlineBorder),
																			)
																		}),
																	)
																})
															})

															// Line 2: Host details (error or phase · endpoint/version · counts)
															ui.Text(func() string {
																app.sidebarRev.Get()
																app.shellRev.Get()
																m := app.msgs()
																e, ok := resolveEntry()
																if !ok {
																	return ""
																}
																hs, hasHS := resolveHostState()
																if hasHS && hs.LastError != nil {
																	return app.localizeRPCError(hs.LastError)
																}
																parts := make([]string, 0, 4)
																if hasHS {
																	phaseLbl := app.localizedPhase(hs.Phase)
																	if pct, ok := client.SyncProgressPercent(hs.SyncLocalSeq, hs.SyncTargetSeq); hs.Phase == client.PhaseSyncingSeq && ok {
																		phaseLbl = fmt.Sprintf("%s %d%%", phaseLbl, pct)
																	}
																	parts = append(parts, phaseLbl)
																} else if isEntryLive(e, nil) {
																	parts = append(parts, m.HostPhaseLive())
																} else {
																	parts = append(parts, m.HostPhaseDisconnected())
																}
																endpoint := ""
																if hasHS && !e.IsLocal {
																	endpoint = compactWSSAddressLabel(hs.Host.Address)
																	if endpoint == "" {
																		endpoint = compactWSSAddressLabel(hs.Host.RelayURL)
																	}
																	if endpoint != "" {
																		parts = append(parts, endpoint)
																	}
																}
																if hasHS && endpoint == "" {
																	if dv := strings.TrimSpace(hs.Host.DaemonVersion); dv != "" {
																		parts = append(parts, "v"+strings.TrimPrefix(dv, "v"))
																	}
																}
																if e.ProjectCount == 0 && e.SessionCount == 0 {
																	parts = append(parts, m.SidebarHostEmptyProjects())
																} else {
																	parts = append(parts, m.SidebarHostCountsSummary(e.ProjectCount, e.SessionCount))
																}
																return strings.Join(parts, " · ")
															}).Style(
																s.FontSize(10),
																s.SingleLine(true),
																s.MinWidth(0),
																s.Dynamic(func() s.Attr {
																	app.sidebarRev.Get()
																	app.shellRev.Get()
																	app.themeRev.Get()
																	if hs, hasHS := resolveHostState(); hasHS && hs.LastError != nil {
																		return s.TextColor(app.currentTheme().BadgeDeletion)
																	}
																	return s.TextColor(s.Palette.TextMuted)
																}),
															).TruncateMiddle()
														})

														ui.Show(isSelected, func() {
															ui.Text("✓").Style(
																s.FontSize(11),
																s.FontWeight(600),
																s.NoShrink(true),
																s.TextColor(s.Palette.Accent),
															)
														})
													})
													btn.OnClick(func() {
														if len(app.sidebarHostScopeEntries()) >= 2 {
															app.SetSidebarHostFilter(hostID)
															hostPanelOpen.Set(false)
															app.notifySidebar()
														}
													})

													// Trailing inline Reconnect button when disconnected in live pool mode
													ui.Show(func() bool {
														app.sidebarRev.Get()
														app.shellRev.Get()
														if app.pool == nil {
															return false
														}
														hs, hasHS := resolveHostState()
														return hasHS && hs.Phase == client.PhaseDisconnected
													}, func() {
														reconnBtn := ui.ButtonBase().Key("btn-sidebar-host-reconnect-"+hostID).
															Group().
															Role(ui.RoleButton).
															Label(func() string {
																app.shellRev.Get()
																return app.msgs().RemoteReconnectAction()
															}).
															Tooltip(func() string {
																app.shellRev.Get()
																if e, ok := resolveEntry(); ok {
																	return app.msgs().RemoteHostConnectLabel(app.localizedHostDisplayName(e))
																}
																return app.msgs().RemoteReconnectAction()
															}).
															KeepFocus().
															TabStop(false).
															Style(
																s.NoShrink(true),
																s.Height(22),
																s.Padding(0, SpaceTight),
																s.Radius(RadiusSM),
																s.Align(s.Center),
																s.Justify(s.Center),
																s.Cursor(s.CursorPointer),
																s.BorderWidth(1),
																transitionInteractiveColors().attr(),
																s.Dynamic(func() s.Attr {
																	app.themeRev.Get()
																	app.shellRev.Get()
																	spec := app.currentTheme()
																	rowHover, _ := app.effectiveSidebarRowStateBg(spec)
																	return s.Of(
																		s.Background(spec.Tokens.TrayBg),
																		s.BorderColor(spec.Tokens.HairlineBorder),
																		s.Hover(s.Background(rowHover)),
																		s.Pressed(s.Background(rowHover)),
																	)
																}),
															)
														reconnBtn.Children(func() {
															ui.Text(func() string {
																app.shellRev.Get()
																return app.msgs().RemoteReconnectAction()
															}).Style(
																s.FontSize(10),
																s.FontWeight(500),
																s.SingleLine(true),
																s.TextColor(s.Palette.Text),
															)
														})
														reconnBtn.OnClick(func() {
															if app.pool == nil {
																return
															}
															hs, hasHS := resolveHostState()
															if !hasHS {
																return
															}
															if isLocalHostState(hs) {
																app.retryLocalConnect()
																return
															}
															hid := hs.Host.ID
															app.beginHostSync(hid)
															app.bgWG.Add(1)
															go func() {
																defer app.bgWG.Done()
																defer func() {
																	app.endHostSync(hid)
																	app.poolDirty.Store(true)
																	app.invalidateUI()
																}()
																ctx, cancel := context.WithTimeout(app.bgCtx, 30*time.Second)
																defer cancel()
																if err := app.pool.ConnectHost(ctx, hid); err != nil {
																	app.enqueueActionError(err)
																} else {
																	app.refreshHostWorkspace(app.bgCtx, hid)
																}
															}()
														})
													})
												})
										})
									})
							})

						// 3. Footer action row: Manage hosts & pairing
						ui.Box().Style(
							s.Width(s.Fill),
							s.Height(1),
							s.Background(func() s.Color {
								app.themeRev.Get()
								return app.currentTheme().Tokens.HairlineBorder
							}),
						)
						manageBtn := ui.ButtonBase().Key("btn-sidebar-host-manage").
							Group().
							Role(ui.RoleButton).
							Label(func() string {
								app.shellRev.Get()
								return app.msgs().SidebarHostDetailsManage()
							}).
							KeepFocus().
							TabStop(false).
							Style(
								s.Width(s.Fill),
								s.Height(26),
								s.Padding(0, Space2),
								s.Gap(Space2),
								s.Radius(RadiusMD),
								s.Align(s.Center),
								s.Justify(s.Start),
								s.Cursor(s.CursorPointer),
								transitionInteractiveColors().attr(),
								rowHoverStyle,
							)
						manageBtn.Children(func() {
							ui.Icon(iconMonitorSmartphone).Style(
								s.Width(13),
								s.Height(13),
								s.NoShrink(true),
								s.TextColor(s.Palette.TextMuted),
								s.GroupHover(s.TextColor(s.Palette.Text)),
							)
							ui.Text(func() string {
								app.shellRev.Get()
								return app.msgs().SidebarHostDetailsManage()
							}).Style(
								s.FontSize(11),
								s.SingleLine(true),
								s.MinWidth(0),
								s.TextColor(s.Palette.TextMuted),
								s.GroupHover(s.TextColor(s.Palette.Text)),
							).TruncateMiddle()
							ui.Spacer()
							ui.Text("›").Style(
								s.FontSize(12),
								s.NoShrink(true),
								s.TextColor(s.Palette.TextMuted),
								s.GroupHover(s.TextColor(s.Palette.Text)),
							)
						})
						manageBtn.OnClick(func() {
							hostPanelOpen.Set(false)
							_ = reg.Execute(actionRemoteHostsOpen, nil)
						})
					})
			})
		})
}

func (app *App) renderSidebarHostProjectSection(hostID string, shortcutSlots *ui.Memo[map[string]int]) {
	resolveEntry := func() (client.SidebarHostScopeEntry, bool) {
		for _, e := range app.sidebarHostScopeEntries() {
			if e.HostID == hostID {
				return e, true
			}
		}
		return client.SidebarHostScopeEntry{}, false
	}
	hostDisplayName := func() string {
		if e, ok := resolveEntry(); ok {
			return app.localizedHostDisplayName(e)
		}
		return hostID
	}
	hostProjectIDs := func(hasQuery bool) []string {
		ids := make([]string, 0, len(app.projects))
		seen := make(map[string]bool, len(app.projects))
		for _, pg := range app.projects {
			if pg == nil || seen[pg.ID] || normalizeSidebarHostID(pg.HostID) != hostID {
				continue
			}
			if hasQuery {
				hasMatch := false
				for _, th := range pg.Threads {
					if th != nil && !th.Pinned && app.indexOfThread(th.ID) >= 0 {
						hasMatch = true
						break
					}
				}
				if !hasMatch {
					continue
				}
			}
			seen[pg.ID] = true
			ids = append(ids, pg.ID)
		}
		return ids
	}
	isFirstVisibleHost := func() bool {
		hasQuery := strings.TrimSpace(ensureString(&app.sidebarQuery).Peek()) != ""
		for _, e := range app.sidebarHostScopeEntries() {
			if hasQuery {
				hasMatch := false
				for _, pg := range app.projects {
					if pg == nil || normalizeSidebarHostID(pg.HostID) != e.HostID {
						continue
					}
					for _, th := range pg.Threads {
						if th != nil && !th.Pinned && app.indexOfThread(th.ID) >= 0 {
							hasMatch = true
							break
						}
					}
					if hasMatch {
						break
					}
				}
				if !hasMatch {
					continue
				}
			}
			return e.HostID == hostID
		}
		return true
	}

	collapseKey := "host:" + hostID

	ui.Column().Key("host-sec-"+hostID).
		Style(
			s.Width(s.Fill),
			s.Gap(0),
			s.Dynamic(func() s.Attr {
				app.sidebarRev.Get()
				app.shellRev.Get()
				app.themeRev.Get()
				ensureString(&app.sidebarQuery).Get()
				if isFirstVisibleHost() {
					return s.Of(s.BorderWidth(0), s.Padding(0, 0))
				}
				return s.Of(
					s.BorderWidth(1, 0, 0, 0),
					s.BorderColor(app.currentTheme().Tokens.HairlineBorder),
					s.Padding(SpaceHair, 0, 0, 0),
				)
			}),
		).
		Children(func() {
			ui.Row().Key("host-sec-hdr-"+hostID).
				Style(s.Width(s.Fill), s.Height(20), s.Align(s.Center), s.Gap(Space1)).
				Children(func() {
					toggleBtn := ui.ButtonBase().Key("host-sec-toggle-"+hostID).
						Group().
						Role(ui.RoleButton).
						Label(func() string {
							app.sidebarRev.Get()
							app.shellRev.Get()
							return hostDisplayName()
						}).
						KeepFocus().
						TabStop(false).
						Style(
							s.Grow(1),
							s.MinWidth(0),
							s.Height(20),
							s.Padding(0, Space1),
							s.Gap(Space1),
							s.Radius(RadiusMD),
							s.Align(s.Center),
							s.Justify(s.Start),
							s.Cursor(s.CursorPointer),
							transitionInteractiveColors().attr(),
							s.Dynamic(func() s.Attr {
								app.themeRev.Get()
								app.shellRev.Get()
								rowHover, _ := app.effectiveSidebarRowStateBg(app.currentTheme())
								return s.Of(s.Hover(s.Background(rowHover)), s.Pressed(s.Background(rowHover)))
							}),
						)
				toggleBtn.Children(func() {
					ui.Text(func() string {
						app.sidebarRev.Get()
						app.shellRev.Get()
						hasQuery := strings.TrimSpace(ensureString(&app.sidebarQuery).Get()) != ""
						if !hasQuery && app.collapsedGroups[collapseKey] {
							return "▸"
						}
						return "▾"
					}).Style(
						s.FontSize(10.5),
						s.SingleLine(true),
						s.NoShrink(true),
						s.Width(10),
						s.TextColor(s.Palette.TextMuted),
						s.GroupHover(s.TextColor(s.Palette.Text)),
					)

					ui.Box().Style(
						s.Width(6),
						s.Height(6),
						s.NoShrink(true),
						s.Radius(RadiusPill),
						s.Background(func() s.Color {
							app.sidebarRev.Get()
							app.shellRev.Get()
							app.themeRev.Get()
							spec := app.currentTheme()
							if e, ok := resolveEntry(); ok && (e.Connected || e.IsLocal) {
								return spec.Tokens.StatusDone
							}
							return s.Palette.TextMuted.Alpha(0.55)
						}),
					)

					ui.Text(func() string {
						app.sidebarRev.Get()
						app.shellRev.Get()
						return hostDisplayName()
					}).Style(
						s.FontSize(11.5),
						s.FontWeight(600),
						s.SingleLine(true),
						s.MinWidth(0),
						s.TextColor(s.Palette.TextMuted),
						s.GroupHover(s.TextColor(s.Palette.Text)),
					).TruncateMiddle()

					ui.Show(func() bool {
						app.sidebarRev.Get()
						app.shellRev.Get()
						e, ok := resolveEntry()
						return ok && formatHostTransportBadge(e.Transport) != ""
					}, func() {
						ui.Text(func() string {
							app.sidebarRev.Get()
							app.shellRev.Get()
							if e, ok := resolveEntry(); ok {
								return formatHostTransportBadge(e.Transport)
							}
							return ""
						}).Style(
							s.FontSize(9),
							s.FontWeight(500),
							s.SingleLine(true),
							s.NoShrink(true),
							s.TextColor(s.Palette.TextMuted),
							s.Padding(1, Space1),
							s.Radius(RadiusSM),
							s.Dynamic(func() s.Attr {
								app.themeRev.Get()
								spec := app.currentTheme()
								return s.Of(
									s.Background(spec.Tokens.TrayBg),
									s.BorderWidth(1),
									s.BorderColor(spec.Tokens.HairlineBorder),
								)
							}),
						)
					})

					ui.Spacer()

					ui.Text(func() string {
						app.sidebarRev.Get()
						app.shellRev.Get()
						hasQuery := strings.TrimSpace(ensureString(&app.sidebarQuery).Get()) != ""
						return fmt.Sprintf("%d", len(hostProjectIDs(hasQuery)))
					}).Key("host-sec-count-"+hostID).
						Style(
							s.FontSize(10.5),
							s.FontFeatures("tnum"),
							s.SingleLine(true),
							s.NoShrink(true),
							s.TextColor(s.Palette.TextMuted),
						).
						ContentTransition(contentTransitionNumeric())
				})
				toggleBtn.OnClick(func() {
					if app.collapsedGroups == nil {
						app.collapsedGroups = make(map[string]bool)
					}
					app.collapsedGroups[collapseKey] = !app.collapsedGroups[collapseKey]
					app.rebuildFlatThreads()
					app.returnToNormalFocus(vim.CtxSidebar)
					app.notifySidebar()
				})

				openBtn := ui.ButtonBase().Key("host-sec-open-proj-"+hostID).
					Group().
					Role(ui.RoleButton).
					Label(func() string {
						app.sidebarRev.Get()
						app.shellRev.Get()
						return app.msgs().SidebarHostOpenProject(hostDisplayName())
					}).
					Tooltip(func() string {
						app.sidebarRev.Get()
						app.shellRev.Get()
						return app.msgs().SidebarHostOpenProject(hostDisplayName())
					}).
					KeepFocus().
					TabStop(false).
					Style(
						s.NoShrink(true),
						s.Width(20),
						s.Height(20),
						s.Radius(RadiusSM),
						s.Align(s.Center),
						s.Justify(s.Center),
						s.Cursor(s.CursorPointer),
						transitionInteractiveColors().attr(),
						s.Dynamic(func() s.Attr {
							app.themeRev.Get()
							app.shellRev.Get()
							rowHover, _ := app.effectiveSidebarRowStateBg(app.currentTheme())
							return s.Of(s.Hover(s.Background(rowHover)), s.Pressed(s.Background(rowHover)))
						}),
					)
				openBtn.Children(func() {
					ui.Text("+").Style(
						s.FontSize(12),
						s.TextColor(s.Palette.TextMuted),
						s.GroupHover(s.TextColor(s.Palette.Text)),
					)
				})
				openBtn.OnClick(func() {
					app.openProjectModalForHost(hostID)
				})
			})

		ui.Show(func() bool {
			app.sidebarRev.Get()
			app.shellRev.Get()
			hasQuery := strings.TrimSpace(ensureString(&app.sidebarQuery).Get()) != ""
			return hasQuery || !app.collapsedGroups[collapseKey]
		}, func() {
			ui.Column().Key("host-sec-projects-"+hostID).
				Style(s.Width(s.Fill), s.Gap(SpaceSnug), transitionDisclosureBody().attr()).
				Children(func() {
					ui.Show(func() bool {
						app.sidebarRev.Get()
						app.shellRev.Get()
						hasQuery := strings.TrimSpace(ensureString(&app.sidebarQuery).Get()) != ""
						return !hasQuery && len(hostProjectIDs(false)) == 0
					}, func() {
						emptyBtn := ui.ButtonBase().Key("host-sec-empty-"+hostID).
							Group().
							Role(ui.RoleButton).
							Label(func() string {
								app.sidebarRev.Get()
								app.shellRev.Get()
								return app.msgs().SidebarHostOpenProject(hostDisplayName())
							}).
							KeepFocus().
							TabStop(false).
							Style(
								s.Width(s.Fill),
								s.Padding(SpaceTight, Space2),
								s.Gap(Space1),
								s.Radius(RadiusMD),
								s.Align(s.Center),
								s.Justify(s.Start),
								s.Cursor(s.CursorPointer),
								transitionInteractiveColors().attr(),
								s.Dynamic(func() s.Attr {
									app.themeRev.Get()
									app.shellRev.Get()
									rowHover, _ := app.effectiveSidebarRowStateBg(app.currentTheme())
									return s.Of(s.Hover(s.Background(rowHover)), s.Pressed(s.Background(rowHover)))
								}),
							)
						emptyBtn.Children(func() {
							ui.Text(func() string {
								app.shellRev.Get()
								return app.msgs().SidebarHostEmptyProjects()
							}).Style(
								s.FontSize(11.5),
								s.SingleLine(true),
								s.MinWidth(0),
								s.Grow(1),
								s.TextColor(s.Palette.TextMuted),
								s.GroupHover(s.TextColor(s.Palette.Text)),
							).TruncateMiddle()
							ui.Text("+").Style(
								s.FontSize(11.5),
								s.NoShrink(true),
								s.TextColor(s.Palette.TextMuted),
								s.GroupHover(s.TextColor(s.Palette.Text)),
							)
						})
						emptyBtn.OnClick(func() {
							app.openProjectModalForHost(hostID)
						})
					}, func() {
						ui.For(func() []string {
							app.sidebarRev.Get()
							app.shellRev.Get()
							hasQuery := strings.TrimSpace(ensureString(&app.sidebarQuery).Get()) != ""
							return hostProjectIDs(hasQuery)
						}, func(id string) string {
							return id
						}, func(projID string) {
							app.renderProjectGroupByID(projID, shortcutSlots)
						})
					})
				})
		})
	})
}

func isSidebarWorkingThread(app *App, th *threadItem) bool {
	if th == nil {
		return false
	}
	if th.PendingApproval != nil ||
		th.Status == protocol.SessionWaitingApproval ||
		th.Status == protocol.SessionError {
		return false
	}
	rollup := app.parentSubagentRollup(th)
	if rollup.WaitingApproval {
		return false
	}
	return app.isThreadRunning(th) || rollup.Count > 0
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
		case th.Pinned:
			main = append(main, th)
		case app.threadNeedsAttention(th):
			main = append(main, th)
		case isSidebarWorkingThread(app, th):
			working = append(working, th)
		case settledShown < sidebarMainSettledLimit:
			main = append(main, th)
			settledShown++
		default:
			settled = append(settled, th)
		}
	}
	return working, main, settled
}

func (app *App) renderSidebarPeekBadge(_ func() bool) {
	countFn := func() int {
		app.sidebarRev.Get()
		app.overlayRev.Get()
		app.shellRev.Get()
		return len(app.allPendingApprovals)
	}
	ui.Show(func() bool { return countFn() > 0 }, func() {
		btn := ui.ButtonBase().Key("btn-sidebar-peek-approvals").
			Group().
			Role(ui.RoleButton).
			Label(func() string {
				app.shellRev.Get()
				return app.msgs().ApprovalPeekBadgeLabel(countFn())
			}).
			Tooltip(func() string {
				app.shellRev.Get()
				return app.msgs().ApprovalPeekBadgeLabel(countFn())
			}).
			KeepFocus().
			TabStop(false).
			Style(
				s.NoShrink(true),
				s.Height(20),
				s.Padding(0, SpaceTight),
				s.Gap(Space1),
				s.Radius(RadiusSM),
				s.Align(s.Center),
				s.Justify(s.Center),
				s.BorderWidth(1),
				s.Cursor(s.CursorPointer),
				transitionInteractiveColors().attr(),
				s.Dynamic(func() s.Attr {
					app.themeRev.Get()
					app.overlayRev.Get()
					tok := app.surfaceTokens()
					if app.IsPeekOverlayOpen() {
						return s.Of(
							s.Background(tok.MenuSelectedBg),
							s.BorderColor(tok.StatusApproval),
						)
					}
					return s.Of(
						s.Background(tok.StatusApproval.Alpha(0.14)),
						s.BorderColor(tok.StatusApproval.Alpha(0.45)),
						s.Hover(s.Background(tok.StatusApproval.Alpha(0.22))),
						s.Pressed(s.Background(tok.StatusApproval.Alpha(0.28))),
					)
				}),
			)
		btn.Children(func() {
			ui.Box().
				AccessHidden(true).
				Style(
					s.Width(6),
					s.Height(6),
					s.Radius(RadiusSM),
					s.NoShrink(true),
					s.Background(func() s.Color {
						app.themeRev.Get()
						return app.surfaceTokens().StatusApproval
					}),
				)
			ui.Text(func() string {
				return fmt.Sprintf("%d", countFn())
			}).Key("sidebar-peek-badge-count").
				Style(
					s.FontSize(10.5),
					s.FontWeight(600),
					s.FontFeatures("tnum"),
					s.SingleLine(true),
					s.NoShrink(true),
					s.TextColor(func() s.Color {
						app.themeRev.Get()
						return app.currentTheme().UI.Text
					}),
				).
				ContentTransition(contentTransitionNumeric())
		})
		btn.OnClick(func() {
			app.TogglePeekOverlay()
		})
	})
}

// renderSidebarNeedsYouCount renders the quiet amber dot + "N need you" count
// that replaced the loud "Next Needs You" banner. Clicking it still runs
// ActionJumpNextNeedsYou so the keyboard and pointer paths stay identical.
func (app *App) renderSidebarNeedsYouCount(rowHoverStyle s.Attr, countFn func() int) {
	reg := app.vim.Registry()
	ui.Show(func() bool { return countFn() > 0 }, func() {
		btn := ui.ButtonBase().Key("btn-sidebar-next-needs-you").
			Group().
			Label(func() string {
				app.shellRev.Get()
				app.themeRev.Get()
				return app.msgs().SidebarJumpNeedsYou()
			}).
			Tooltip(func() string {
				app.shellRev.Get()
				app.themeRev.Get()
				return app.msgs().SidebarJumpNeedsYou()
			}).
			KeepFocus().
			Style(
				s.NoShrink(true),
				s.Padding(SpaceHair, SpaceTight),
				s.Gap(Space1),
				s.Radius(RadiusMD),
				s.Align(s.Center),
				s.Cursor(s.CursorPointer),
				transitionInteractiveColors().attr(),
				rowHoverStyle,
			)
		btn.Children(func() {
			ui.Box().Style(
				s.Width(6),
				s.Height(6),
				s.Radius(RadiusPill),
				s.Background(func() s.Color {
					app.themeRev.Get()
					return app.currentTheme().Tokens.StatusApproval
				}),
			)
			ui.Text(func() string {
				app.shellRev.Get()
				app.themeRev.Get()
				return app.msgs().SidebarNeedsYouCount(countFn())
			}).Key("sidebar-next-needs-you-text").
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
	})
}

func renderSidebarSectionHeader(
	rowHoverStyle s.Attr,
	key string,
	titleFn func() string,
	countFn func() int,
	expanded *ui.Signal[bool],
	onToggle func(),
	trailing func(),
) {
	ui.Row().Key(key+"-row").Style(s.Width(s.Fill), s.Gap(Space1), s.Align(s.Center)).Children(func() {
		hdr := ui.ButtonBase().Key(key).
			Group().
			Label(titleFn).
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
				rowHoverStyle,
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
			ui.Text(titleFn).
				Style(
					s.FontSize(11),
					s.FontWeight(600),
					s.SingleLine(true),
					s.MinWidth(0),
					s.TextColor(s.Palette.TextMuted),
					s.GroupHover(s.TextColor(s.Palette.Text)),
				).TruncateMiddle()

			ui.Text(func() string {
				return fmt.Sprintf("%d", countFn())
			}).Key(key+"-count").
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

const (
	sidebarTitleFontSize        float32 = 14
	sidebarSettledTitleFontSize float32 = 13
	sidebarMetaFontSize         float32 = 12
	sidebarStatusFontSize       float32 = 11
	sidebarProjectHeaderSize    float32 = 14
	sidebarWorkingLoaderSize    float32 = 11
)

func sidebarTitleFontWeight(receded bool) int {
	if receded {
		return GeneratedMetrics().Typography.VFWeightRegular
	}
	return GeneratedMetrics().Typography.VFWeightMedium
}

func isSidebarThreadReceded(app *App, th *threadItem, isSelected bool) bool {
	if th == nil || isSelected {
		return false
	}
	return !isSidebarWorkingThread(app, th) && !app.threadNeedsAttention(th) && !th.Unread && th.Status == protocol.SessionStopped
}

func threadIDsOf(threads []*threadItem) []string {
	if len(threads) == 0 {
		return nil
	}
	ids := make([]string, 0, len(threads))
	seen := make(map[string]bool, len(threads))
	for _, th := range threads {
		if th == nil || th.ID == "" || seen[th.ID] {
			continue
		}
		seen[th.ID] = true
		ids = append(ids, th.ID)
	}
	return ids
}

func (app *App) renderSidebarShortcutBadgeReactive(threadID string, slot int) {
	if slot < 1 || slot > maxSidebarShortcutSlots {
		return
	}
	hint, bound := app.sessionSlotShortcutHint(slot)
	if !bound {
		return
	}
	ui.Box().Key("thread-shortcut-badge-"+threadID).
		Label(hint).
		Tooltip(hint).
		Style(
			s.MinWidth(15),
			s.Height(15),
			s.Padding(0, 3),
			s.NoShrink(true),
			s.Align(s.Center),
			s.Justify(s.Center),
			s.Radius(RadiusSM),
			s.BorderWidth(1),
			s.Dynamic(func() s.Attr {
				activeID := ensureString(&app.activeThreadIDSig).Get()
				app.themeRev.Get()
				curSpec := app.currentTheme()
				if activeID != "" && activeID == threadID {
					return s.Of(
						s.Background(curSpec.UI.Accent.Alpha(0.16)),
						s.BorderColor(curSpec.UI.Accent.Alpha(0.42)),
					)
				}
				return s.Of(
					s.Background(curSpec.Tokens.TrayBg),
					s.BorderColor(curSpec.Tokens.HairlineBorder),
				)
			}),
		).
		Children(func() {
			ui.Textf("%d", slot).
				Style(
					s.FontSize(10),
					s.FontWeight(600),
					s.FontFeatures("tnum"),
					s.SingleLine(true),
					s.TextColor(func() s.Color {
						activeID := ensureString(&app.activeThreadIDSig).Get()
						app.themeRev.Get()
						if activeID != "" && activeID == threadID {
							return app.currentTheme().UI.Accent
						}
						return s.Palette.TextMuted
					}),
				)
		})
}

func (app *App) threadStatusDot(th *threadItem) client.SessionCardStatusDot {
	if th == nil {
		return client.SessionCardDotNone
	}
	rollup := app.parentSubagentRollup(th)
	return client.ResolveSessionCardStatusDot(
		th.Status,
		app.isThreadRunning(th) || rollup.Count > 0,
		th.PendingApproval != nil || rollup.WaitingApproval,
		th.Unread,
		false,
	)
}

func (app *App) effectiveSidebarRestingBg(spec ThemeSpec) s.Color {
	app.uiCtxMu.Lock()
	c := app.uiCtx
	app.uiCtxMu.Unlock()
	inset := app.insetCards
	if c != nil {
		inset = app.usesInsetCardChrome(computeTitleBarClearance(c.TitleBar().Get()))
	}
	if inset {
		return spec.Tokens.CardBg
	}
	return spec.SidebarBg
}

type sidebarHarnessUnreadBadge struct {
	show      bool
	keyPrefix string
	label     string
	compact   bool
}

func (app *App) renderSidebarUnreadBadgeOverlay(
	spec ThemeSpec,
	threadID string,
	badge sidebarHarnessUnreadBadge,
	isSelFn func() bool,
	absolute bool,
) {
	if !badge.show {
		return
	}
	badgeDim := sidebarUnreadBadgeSize
	insetTop := float32(-2.5)
	insetRight := float32(-2.5)
	if badge.compact {
		badgeDim = sidebarUnreadBadgeCompactSize
		insetTop = -2
		insetRight = -2
	}
	attrs := []s.Attr{
		s.Width(badgeDim),
		s.Height(badgeDim),
		s.Radius(RadiusPill),
		s.NoShrink(true),
		s.Background(spec.Tokens.StatusFailed),
		s.BorderWidth(1),
		s.Dynamic(func() s.Attr {
			app.themeRev.Get()
			app.shellRev.Get()
			curSpec := app.currentTheme()
			rowHover, rowSelected := app.effectiveSidebarRowStateBg(curSpec)
			if isSelFn != nil && isSelFn() {
				return s.BorderColor(rowSelected)
			}
			return s.Of(
				s.BorderColor(app.effectiveSidebarRestingBg(curSpec)),
				s.GroupHover(s.BorderColor(rowHover)),
			)
		}),
	}
	if absolute {
		attrs = append(attrs,
			s.Position(s.Absolute),
			s.Top(insetTop),
			s.Right(insetRight),
		)
	}
	ui.Box().
		Key(badge.keyPrefix + "-" + threadID).
		Role(ui.RoleStatus).
		Label(badge.label).
		Tooltip(badge.label).
		Style(attrs...)
}

type threadRowContentKey struct {
	exists             bool
	title              string
	projectID          string
	projectName        string
	iconHash           string
	branch             string
	isMainWT           bool
	status                protocol.SessionStatus
	running               bool
	activeSubagentCount   int
	subagentNeedsApproval bool
	hasPendingAppr        bool
	apprIsQuestion     bool
	apprSummary        string
	hasLastErr         bool
	lastErrCode        string
	unread             bool
	muted              bool
	pinned             bool
	age                string
	completedAge       string
	activeElapsed      string
	escalationTier     client.EscalationTier
	additions          int
	deletions          int
	harness            protocol.HarnessKind
	lastTurnHarness    protocol.HarnessKind
	usedHarnessesKey   string
	draftPreview       string
	parentSessionID    string
	parentLabel        string
	overlapCount       int
	shortcutSlot       int
	shortcutHint       string
	omitProjectLine    bool
	hasTreeLine        bool
	depth              int
	nestedUnderParent  bool
	hasNestedChildren  bool
	outerStemContinues bool
	isLastChild        bool
	themeRev           uint64
	locale             string
	animate            bool
	reduceMotion       bool
}

func (app *App) renderThreadRowByID(
	threadID string,
	highlightedCard bool,
	omitProjectLine bool,
	shortcutSlots *ui.Memo[map[string]int],
	tree sidebarTreeLineSpec,
) {
	_ = highlightedCard
	c := ui.Current()

	rowLayoutAttrs := []s.Attr{
		s.Width(s.Fill),
		s.Radius(RadiusLG),
		s.Cursor(s.CursorPointer),
		transitionSidebarRow().attr(),
		s.Gap(0),
		s.Align(s.Stretch),
	}
	if tree.enabled {
		rowLayoutAttrs = append(rowLayoutAttrs, s.Padding(0, Space2, 0, 0))
	} else {
		rowLayoutAttrs = append(rowLayoutAttrs, s.Padding(0, Space2, 0, Space2))
	}
	rowLayoutAttrs = append(rowLayoutAttrs,
		s.Dynamic(func() s.Attr {
			activeID := ensureString(&app.activeThreadIDSig).Get()
			app.themeRev.Get()
			app.shellRev.Get()
			app.sidebarRev.Get()
			app.sidebarAgeTickRev.Get()
			app.settingsRev.Get()
			spec := app.currentTheme()
			rowHover, rowSelected := app.effectiveSidebarRowStateBg(spec)
			rowPressed := app.effectiveSidebarRowPressedBg(spec)
			var escBorder s.Attr
			if th := app.threadByID(threadID); th != nil && app.threadWaitingEscalationTier(th, app.now()) >= client.EscalationRing {
				escBorder = s.Of(
					s.BorderWidth(1),
					s.BorderColor(spec.Tokens.StatusApproval.Alpha(0.55)),
				)
			} else {
				escBorder = s.BorderWidth(0)
			}
			if activeID != "" && activeID == threadID {
				return s.Of(
					s.Background(rowSelected),
					escBorder,
					s.Pressed(s.Scale(0.985)),
				)
			}
			return s.Of(
				s.Background(spec.Transparent),
				escBorder,
				s.Hover(s.Background(rowHover)),
				s.Pressed(s.Background(rowPressed), s.Scale(0.985)),
			)
		}),
	)

	row := ui.Row().Key("thread-"+threadID).
		Group().
		Role(ui.RoleButton).
		Label(func() string {
			app.sidebarRev.Get()
			app.shellRev.Get()
			if th := app.threadByID(threadID); th != nil {
				return th.Title
			}
			return ""
		}).
		KeepFocus().
		TabStop(false).
		Style(rowLayoutAttrs...)

	row.OnClick(func() {
		cur := app.threadByID(threadID)
		if cur == nil {
			return
		}
		if app.vimEnabled {
			app.returnToNormalFocus(vim.CtxSidebar)
		} else {
			app.prepareStandardModeThreadClick()
		}
		for pi, pg := range app.projects {
			if pg.ID == cur.ProjectID {
				app.selectedProjIdx = pi
				break
			}
		}
		wasSame := cur.ID == app.activeThreadID
		app.selectActiveThread(cur)
		if !app.vimEnabled && wasSame && app.vim.Context() != vim.CtxComposer {
			app.focusStandardComposerIfReady()
		}
	})
	app.attachThreadContextMenuByID(row, threadID)

	row.Children(func() {
		ui.DynamicOn(func() threadRowContentKey {
			app.sidebarRev.Get()
			app.shellRev.Get()
			app.sidebarAgeTickRev.Get()
			activeID := ensureString(&app.activeThreadIDSig).Get()
			themeRev := app.themeRev.Get()
			app.settingsRev.Get()
			var treeMeta client.SidebarTreeRowMeta
			if tree.metaFn != nil {
				ensureString(&app.sidebarQuery).Get()
				treeMeta = tree.metaFn()
			}
			th := app.threadByID(threadID)
			if th == nil {
				return threadRowContentKey{}
			}
			isActive := activeID != "" && activeID == th.ID
			draftPreview := app.threadDraftSnippet(th.ID, isActive)
			var slot int
			if shortcutSlots != nil {
				slot = shortcutSlots.Get()[threadID]
			} else {
				slot = app.sidebarShortcutSlotMap()[threadID]
			}
			hint, _ := app.sessionSlotShortcutHint(slot)
			iconHash, _ := app.resolveThreadProjectIcon(th)
			apprSummary := ""
			if th.PendingApproval != nil {
				apprSummary = approvalRequestSummary(th.PendingApproval)
			}
			lastErrCode := ""
			if th.LastError != nil {
				lastErrCode = string(th.LastError.Error.ErrorCode)
			}
			parentLabel := ""
			if strings.TrimSpace(th.ParentSessionID) != "" {
				_, parentLabel, _ = app.resolveParentThread(th)
			}
			subRollup := app.parentSubagentRollup(th)
			trailingKind := client.ResolveSessionTrailingKind(
				th.Status,
				app.isThreadRunning(th),
				th.PendingApproval != nil,
				isQuestionApproval(th.PendingApproval),
				subRollup.WaitingApproval,
				subRollup.Count,
				th.Unread,
				th.Archived,
			)
			now := app.now()
			completedAge := ""
			activeElapsed := ""
			switch trailingKind {
			case client.SidebarTrailingCompletedAge:
				completedAge = app.formatSidebarCompletedAge(th, now)
			case client.SidebarTrailingApproval, client.SidebarTrailingApprovalQuestion:
				activeElapsed = app.formatSidebarElapsed(app.effectiveThreadWaitingSince(th), now)
			case client.SidebarTrailingWorking, client.SidebarTrailingSubagentWorking:
				activeElapsed = app.formatSidebarElapsed(app.effectiveThreadWorkingSince(th), now)
			}
			escalationTier := app.threadWaitingEscalationTier(th, now)
			return threadRowContentKey{
				exists:                true,
				title:                 th.Title,
				projectID:             th.ProjectID,
				projectName:           th.ProjectName,
				iconHash:              iconHash,
				branch:                th.SourceBranch(),
				isMainWT:              th.IsMainWorktree,
				status:                th.Status,
				running:               app.isThreadRunning(th),
				activeSubagentCount:   subRollup.Count,
				subagentNeedsApproval: subRollup.WaitingApproval,
				hasPendingAppr:        th.PendingApproval != nil,
				apprIsQuestion:     isQuestionApproval(th.PendingApproval),
				apprSummary:        apprSummary,
				hasLastErr:         th.LastError != nil,
				lastErrCode:        lastErrCode,
				unread:             th.Unread,
				muted:              th.Muted,
				pinned:             th.Pinned,
				age:                th.Age,
				completedAge:       completedAge,
				activeElapsed:      activeElapsed,
				escalationTier:     escalationTier,
				additions:          th.Additions,
				deletions:          th.Deletions,
				harness:            th.Harness,
				lastTurnHarness:    th.effectiveLastTurnHarness(),
				usedHarnessesKey:   th.displayHarnessesKey(),
				draftPreview:       draftPreview,
				parentSessionID:    th.ParentSessionID,
				parentLabel:        parentLabel,
				overlapCount:       th.OverlapCount,
				shortcutSlot:       slot,
				shortcutHint:       hint,
				omitProjectLine:    omitProjectLine,
				hasTreeLine:        tree.enabled,
				depth:              treeMeta.Depth,
				nestedUnderParent:  treeMeta.NestedUnderParent,
				hasNestedChildren:  treeMeta.HasNestedChildren,
				outerStemContinues: treeMeta.OuterStemContinues,
				isLastChild:        treeMeta.IsLastBranch,
				themeRev:           themeRev,
				locale:             app.effectiveLocale(),
				animate:            app.shouldAnimateThinkingIn(c),
				reduceMotion:       c != nil && c.Preferences().ReduceMotion,
			}
		}, func(k threadRowContentKey) {
			th := app.threadByID(threadID)
			if !k.exists || th == nil {
				return
			}
			spec := app.currentTheme()
			m := app.msgs()
			dot := app.threadStatusDot(th)
			hasMascot := dot == client.SessionCardDotWorking || dot == client.SessionCardDotNeedsInput
			unreadBadge := sidebarHarnessUnreadBadge{
				show:      dot == client.SessionCardDotCompletedUnread,
				keyPrefix: "thread-status-dot",
				label:     m.SidebarStatusDotCompletedUnread(),
				compact:   k.nestedUnderParent,
			}
			recededUnselected := isSidebarThreadReceded(app, th, false)
			isSelFn := func() bool {
				activeID := ensureString(&app.activeThreadIDSig).Get()
				return activeID != "" && activeID == threadID
			}

			titleFontSize := sidebarTitleFontSize
			iconSize := float32(15)
			padV := SpaceTight
			if k.nestedUnderParent {
				titleFontSize = sidebarSettledTitleFontSize
				iconSize = 13
				padV = SpaceHair
			}

			renderThreadTitle := func(fillWidth bool) {
				type threadFlashKey struct {
					query    string
					themeRev uint64
				}
				widthAttr := s.Grow(1)
				if fillWidth {
					widthAttr = s.Width(s.Fill)
				}
				boxAttrs := []s.Attr{s.MinWidth(0), widthAttr}
				ui.DynamicOn(func() threadFlashKey {
					app.overlayRev.Get()
					app.vimRev.Get()
					if !app.isFlashActive() || app.flashRuntime == nil {
						return threadFlashKey{}
					}
					q := app.flashRuntime.Query()
					if q == "" {
						return threadFlashKey{}
					}
					return threadFlashKey{query: q, themeRev: app.themeRev.Get()}
				}, func(fk threadFlashKey) {
					if fk.query != "" {
						ui.Box().Style(boxAttrs...).Children(func() {
							app.renderFlashTextLineWeighted(
								app.currentTheme(),
								"thread:"+th.ID,
								th.Title,
								titleFontSize,
								s.Palette.Text,
								sidebarTitleFontWeight(k.nestedUnderParent),
								false,
							)
						})
						return
					}
					ui.Text(th.Title).
						Style(
							s.FontSize(titleFontSize),
							s.SingleLine(true),
							s.MinWidth(0),
							widthAttr,
							s.Dynamic(func() s.Attr {
								if isSelFn() {
									return s.Of(
										s.FontWeight(sidebarTitleFontWeight(false)),
										s.TextColor(s.Palette.Text),
									)
								}
								if recededUnselected {
									if k.nestedUnderParent {
										return s.Of(
											s.FontWeight(sidebarTitleFontWeight(true)),
											s.TextColor(s.Palette.Text.Alpha(0.72)),
											s.GroupHover(
												s.FontWeight(sidebarTitleFontWeight(false)),
												s.TextColor(s.Palette.Text),
											),
										)
									}
									return s.Of(
										s.FontWeight(sidebarTitleFontWeight(true)),
										s.TextColor(s.Palette.Text.Alpha(0.72)),
										s.GroupHover(s.TextColor(s.Palette.Text)),
									)
								}
								if k.nestedUnderParent {
									return s.Of(
										s.FontWeight(sidebarTitleFontWeight(true)),
										s.TextColor(s.Palette.Text.Alpha(0.84)),
										s.GroupHover(
											s.FontWeight(sidebarTitleFontWeight(false)),
											s.TextColor(s.Palette.Text),
										),
									)
								}
								return s.Of(
									s.FontWeight(sidebarTitleFontWeight(false)),
									s.TextColor(s.Palette.Text.Alpha(0.88)),
									s.GroupHover(s.TextColor(s.Palette.Text)),
								)
							}),
						)
				})
			}

			renderRowContent := func() {
				harnesses := th.displayHarnesses()
				leadW := sidebarHarnessStackWidth(len(harnesses), iconSize)
				if hasMascot {
					leadW = sidebarMascotCompositeWidth(len(harnesses), k.nestedUnderParent)
				}
				renderTitleLeading := func() {
					if hasMascot {
						app.renderSidebarMascotWithHarnessOverlap(
							spec,
							th,
							"thread-status-dot",
							"thread-last-harness",
							dot,
							k.nestedUnderParent,
							isSelFn,
							k.animate,
							k.reduceMotion,
						)
						return
					}
					app.renderSidebarLastTurnHarnessLogo(spec, th, "thread-last-harness", iconSize, isSelFn, unreadBadge)
				}

				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
					if omitProjectLine {
						// Clean 2-line thread card inside a Project folder:
						// Line 1: [leading harness / mascot+harness overlap] [1-9 shortcut badge] Title + [pin] [mute] + right-aligned Status / ○✓
						ui.Row().Style(s.Width(s.Fill), s.Gap(Space1), s.Align(s.Center)).Children(func() {
							renderTitleLeading()
							app.renderSidebarShortcutBadgeReactive(th.ID, k.shortcutSlot)
							renderThreadTitle(false)
							if th.Pinned {
								ui.Icon(iconPin).
									Key("thread-pinned-icon-"+th.ID).
									Tooltip(m.SidebarBadgePinned()).
									Style(s.Width(11), s.Height(11), s.NoShrink(true), s.TextColor(s.Palette.Accent))
							}
							if th.Muted {
								ui.Icon(iconBellOff).
									Tooltip(m.SidebarBadgeMuted()).
									Style(s.Width(11), s.Height(11), s.NoShrink(true), s.TextColor(s.Palette.TextMuted))
							}
							app.renderThreadLine1Status(spec, th, k.completedAge, k.activeElapsed, k.escalationTier, k.animate, k.reduceMotion)
						})
					} else {
						// Line 1: 2-char tinted project badge + Project Name + right-aligned Status / ○✓ / ○? / completed age
						ui.Row().Style(s.Width(s.Fill), s.Gap(Space1), s.Align(s.Center)).Children(func() {
							projName := strings.TrimSpace(th.ProjectName)
							if projName != "" {
								iconHash, iconB64 := app.resolveThreadProjectIcon(th)
								renderProjectBadge(spec, th.ProjectID, projName, iconHash, iconB64, 16, 16, 9, 1, 4)
								ui.Text(projName).
									Style(
										s.FontSize(sidebarMetaFontSize),
										s.FontWeight(GeneratedMetrics().Typography.VFWeightRegular),
										s.SingleLine(true),
										s.MinWidth(0),
										s.TextColor(s.Palette.TextMuted),
										s.Grow(1),
									)
							} else {
								ui.Text("◌").
									Style(s.FontSize(10), s.SingleLine(true), s.NoShrink(true), s.TextColor(s.Palette.TextMuted))
								ui.Text(m.SidebarNoProject()).
									Style(
										s.FontSize(sidebarMetaFontSize),
										s.FontWeight(GeneratedMetrics().Typography.VFWeightRegular),
										s.SingleLine(true),
										s.MinWidth(0),
										s.TextColor(s.Palette.TextMuted),
										s.Grow(1),
									)
							}

							app.renderThreadLine1Status(spec, th, k.completedAge, k.activeElapsed, k.escalationTier, k.animate, k.reduceMotion)
						})

						// Line 2: [leading harness / mascot+harness overlap] [1-9 shortcut badge] Thread Title + Pin/Mute
						ui.Row().Style(s.Width(s.Fill), s.Gap(Space1), s.Align(s.Center)).Children(func() {
							renderTitleLeading()
							app.renderSidebarShortcutBadgeReactive(th.ID, k.shortcutSlot)
							renderThreadTitle(false)
							if th.Pinned {
								ui.Icon(iconPin).
									Key("thread-pinned-icon-"+th.ID).
									Tooltip(m.SidebarBadgePinned()).
									Style(s.Width(11), s.Height(11), s.NoShrink(true), s.TextColor(s.Palette.Accent))
							}
							if th.Muted {
								ui.Icon(iconBellOff).
									Tooltip(m.SidebarBadgeMuted()).
									Style(s.Width(11), s.Height(11), s.NoShrink(true), s.TextColor(s.Palette.TextMuted))
							}
						})
					}

					// Draft preview & Branch/Worktree lines (indented cleanly under title text to match single icon, stacked icons, or mascot+harness overlap):
					branchPadLeft := float32(0)
					if leadW > 0 {
						branchPadLeft = leadW + Space1
					}
					if k.draftPreview != "" {
						ui.Row().
							Key("thread-draft-"+th.ID).
							Style(s.Width(s.Fill), s.Padding(0, 0, 0, branchPadLeft), s.Gap(Space1), s.Align(s.Center)).
							Children(func() {
								ui.Text(m.SidebarDraftPrefix()).
									Style(
										s.FontSize(sidebarMetaFontSize),
										s.FontWeight(GeneratedMetrics().Typography.VFWeightSemibold),
										s.SingleLine(true),
										s.NoShrink(true),
										s.TextColor(spec.Tokens.StatusFailed),
									)
								ui.Text(k.draftPreview).
									Style(
										s.FontSize(sidebarMetaFontSize),
										s.FontWeight(GeneratedMetrics().Typography.VFWeightRegular),
										s.SingleLine(true),
										s.Ellipsis("…"),
										s.MinWidth(0),
										s.Grow(1),
										s.TextColor(s.Palette.TextMuted),
									)
							})
					}
					// [child lineage pill] + worktree icon + branch + overlap + diff stats.
					ui.Row().Style(s.Width(s.Fill), s.Padding(0, 0, 0, branchPadLeft), s.Gap(Space1), s.Align(s.Center)).Children(func() {
						app.renderSidebarChildLineageBadge(spec, th, k.depth)
						branch := th.SourceBranch()
						if branch == "" {
							branch = "main"
						}
						ui.Icon(worktreeIcon(th.IsMainWorktree)).Style(s.Width(12), s.Height(12), s.NoShrink(true), s.TextColor(s.Palette.TextMuted))
						ui.Text(branch).
							Style(
								s.FontSize(sidebarMetaFontSize),
								s.FontWeight(GeneratedMetrics().Typography.VFWeightRegular),
								s.SingleLine(true),
								s.MinWidth(0),
								s.TextColor(s.Palette.TextMuted),
								s.Grow(1),
							).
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
					})
				})
			}

			lineCol := spec.Tokens.HairlineBorder
			innerCol := spec.Tokens.StatusPlan.Alpha(0.55)
			if k.nestedUnderParent {
				connW := sidebarSubTreeIndentW
				if k.hasTreeLine {
					connW = sidebarTreeConnectorW + sidebarSubTreeIndentW
				}
				hasOuter := k.hasTreeLine
				outerCont := k.outerStemContinues
				isLast := k.isLastChild
				ui.Box().Key("thread-tree-"+th.ID).
					AccessHidden(true).
					Style(s.Width(connW), s.Height(s.Fill), s.NoShrink(true)).
					Draw(func(p *ui.Painter, r ui.Rect) {
						drawSidebarNestedTreeConnector(p, r, lineCol, innerCol, hasOuter, outerCont, isLast)
					})
			} else if k.hasTreeLine {
				isLast := k.isLastChild
				ui.Box().Key("thread-tree-"+th.ID).
					AccessHidden(true).
					Style(s.Width(sidebarTreeConnectorW), s.Height(s.Fill), s.NoShrink(true)).
					Draw(func(p *ui.Painter, r ui.Rect) {
						drawSidebarTreeConnector(p, r, lineCol, isLast)
					})
			}

			contentRow := ui.Row().Style(
				s.Grow(1),
				s.MinWidth(0),
				s.Align(s.Center),
				s.Gap(SpaceTight),
				s.Padding(padV, 0),
			)
			if !k.nestedUnderParent && k.hasNestedChildren {
				stubStartY := sidebarParentStubStartY2Line
				if !k.omitProjectLine {
					stubStartY = sidebarParentStubStartY3Line
				}
				mascotPresent := hasMascot
				is2Line := k.omitProjectLine
				padTop := padV
				contentRow.Draw(func(p *ui.Painter, r ui.Rect) {
					y := stubStartY
					if mascotPresent && is2Line {
						// Start below the title-line mascot artwork so the vertical stub never strikes through it.
						mascotBottom := padTop + sidebarMascotSize + 1
						if mascotBottom > y {
							y = mascotBottom
						}
					}
					drawSidebarParentDownStub(p, r, innerCol, y)
				})
			}
			contentRow.Children(renderRowContent)
		})
	})
}

func (app *App) renderThreadLine1Status(
	spec ThemeSpec,
	th *threadItem,
	completedAge string,
	activeElapsed string,
	escalationTier client.EscalationTier,
	animate, reduceMotion bool,
) {
	m := app.msgs()
	rollup := app.parentSubagentRollup(th)
	trailingKind := client.ResolveSessionTrailingKind(
		th.Status,
		app.isThreadRunning(th),
		th.PendingApproval != nil,
		isQuestionApproval(th.PendingApproval),
		rollup.WaitingApproval,
		rollup.Count,
		th.Unread,
		th.Archived,
	)

	// Status labels are glyph + colored text only (no tinted pill background).
	statusText := func(text, tip string, col s.Color) {
		el := ui.Text(text).
			Style(s.FontSize(sidebarStatusFontSize), s.FontWeight(GeneratedMetrics().Typography.VFWeightMedium), s.SingleLine(true), s.NoShrink(true), s.TextColor(col))
		if tip != "" {
			el.Tooltip(tip)
		}
	}

	renderApprovalCircle := func(col s.Color, label, tip string) {
		ui.Box().Key("thread-approval-circle-"+th.ID).
			Role(ui.RoleStatus).
			Label(label).
			Tooltip(tip).
			Style(s.Width(15), s.Height(15), s.NoShrink(true)).
			Draw(func(p *ui.Painter, r ui.Rect) {
				drawSidebarApprovalQuestionCircle(p, r, col)
			})
	}

	switch trailingKind {
	case client.SidebarTrailingApprovalQuestion, client.SidebarTrailingApproval:
		tip := m.SidebarBadgeApproval()
		if th.PendingApproval != nil || th.Status == protocol.SessionWaitingApproval {
			if th.PendingApproval != nil {
				cmd := strings.TrimSpace(th.PendingApproval.Command)
				if cmd == "" {
					cmd = strings.TrimSpace(th.PendingApproval.FilePath)
				}
				if cmd == "" && isQuestionApproval(th.PendingApproval) {
					if len(th.PendingApproval.Questions) > 0 {
						cmd = strings.TrimSpace(th.PendingApproval.Questions[0].Question)
					}
					if cmd == "" {
						cmd = strings.TrimSpace(th.PendingApproval.Title)
					}
				}
				if cmd == "" {
					cmd = approvalRequestSummary(th.PendingApproval)
				}
				if cmd != "" {
					tip = m.SidebarSubtitleApproval(cmd)
				}
			}
		} else if rollup.WaitingApproval {
			if subs := app.activeSubagentsForThread(th); len(subs) > 0 {
				if len(subs) == 1 {
					tip = m.SubagentTrayApprovalSingle(subs[0].Title)
				} else {
					waiting := 0
					for _, it := range subs {
						if it.WaitingApproval {
							waiting++
						}
					}
					tip = m.SubagentTrayApprovalMany(len(subs), max(1, waiting))
				}
			}
		}
		ui.Row().Key("thread-approval-trailing-"+th.ID).
			Style(s.Align(s.Center), s.Gap(Space1), s.NoShrink(true)).
			Children(func() {
				if strings.TrimSpace(activeElapsed) != "" {
					elapsedCol := s.Palette.TextMuted
					if escalationTier >= client.EscalationRing {
						elapsedCol = spec.Tokens.StatusApproval
					}
					ui.Text(activeElapsed).
						Key("thread-waiting-elapsed-"+th.ID).
						Style(
							s.FontSize(sidebarStatusFontSize),
							s.FontWeight(GeneratedMetrics().Typography.VFWeightRegular),
							s.FontFeatures("tnum"),
							s.SingleLine(true),
							s.NoShrink(true),
							s.TextColor(elapsedCol),
						)
				}
				if trailingKind == client.SidebarTrailingApprovalQuestion {
					renderApprovalCircle(spec.Tokens.StatusPlan, m.ApprovalBoundaryQuestion(), tip)
				} else {
					renderApprovalCircle(spec.Tokens.StatusApproval, m.SidebarBadgeApproval(), tip)
				}
			})
	case client.SidebarTrailingError:
		tip := m.SidebarBadgeError()
		if th.LastError != nil {
			rpcCopy := th.LastError.Error
			if localized := strings.TrimSpace(app.localizeRPCError(&rpcCopy)); localized != "" {
				tip = m.SidebarSubtitleError(localized)
			}
		}
		statusText("✕ "+m.SidebarBadgeError(), tip, spec.Tokens.StatusFailed)
	case client.SidebarTrailingWorking:
		workingCol := spec.Tokens.StatusWorking
		thID := th.ID
		ui.Row().Key("sidebar-working-badge-"+thID).
			Style(
				s.Align(s.Center),
				s.Gap(Space1),
				s.NoShrink(true),
			).
			Children(func() {
				ui.Box().Key("sidebar-working-loader-"+thID).
					AccessHidden(true).
					Style(
						s.Width(sidebarWorkingLoaderSize),
						s.Height(sidebarWorkingLoaderSize),
						s.NoShrink(true),
					).
					Draw(func(p *ui.Painter, r ui.Rect) {
						cur := app.threadByID(thID)
						liveAnim := animate && cur != nil && app.isThreadRunning(cur)
						drawBootSpinnerLoader(p, r, workingCol, workingCol, liveAnim, reduceMotion)
					})
				ui.Text(m.SidebarBadgeWorking()).
					Style(
						s.FontSize(sidebarStatusFontSize),
						s.FontWeight(GeneratedMetrics().Typography.VFWeightMedium),
						s.SingleLine(true),
						s.NoShrink(true),
						s.TextColor(workingCol),
					)
				if strings.TrimSpace(activeElapsed) != "" {
					ui.Text(activeElapsed).
						Key("thread-working-elapsed-"+thID).
						Style(
							s.FontSize(sidebarStatusFontSize),
							s.FontWeight(GeneratedMetrics().Typography.VFWeightRegular),
							s.FontFeatures("tnum"),
							s.SingleLine(true),
							s.NoShrink(true),
							s.TextColor(s.Palette.TextMuted),
						)
				}
			})
	case client.SidebarTrailingSubagentWorking:
		workingCol := spec.Tokens.StatusWorking
		if workingCol.A == 0 && spec.UI != nil {
			workingCol = spec.UI.Accent
		}
		thID := th.ID
		badgeText := m.SidebarSubagentRunningBadge(rollup.Count)
		tip := badgeText
		if subs := app.activeSubagentsForThread(th); len(subs) > 0 {
			if len(subs) == 1 {
				tip = m.SubagentTrayRunningSingle(subs[0].Title)
			} else {
				tip = m.SubagentTrayRunningMany(len(subs), subs[0].Title)
			}
		}
		ui.Row().Key("sidebar-subagent-working-badge-"+thID).
			Tooltip(tip).
			Style(
				s.Align(s.Center),
				s.Gap(Space1),
				s.NoShrink(true),
			).
			Children(func() {
				ui.Box().Key("sidebar-subagent-working-loader-"+thID).
					AccessHidden(true).
					Style(
						s.Width(sidebarWorkingLoaderSize),
						s.Height(sidebarWorkingLoaderSize),
						s.NoShrink(true),
					).
					Draw(func(p *ui.Painter, r ui.Rect) {
						cur := app.threadByID(thID)
						liveAnim := animate && cur != nil && app.parentSubagentRollup(cur).Count > 0
						drawBootSpinnerLoader(p, r, workingCol, workingCol, liveAnim, reduceMotion)
					})
				ui.Text(badgeText).
					Style(
						s.FontSize(sidebarStatusFontSize),
						s.FontWeight(GeneratedMetrics().Typography.VFWeightMedium),
						s.SingleLine(true),
						s.NoShrink(true),
						s.TextColor(workingCol),
					)
				if strings.TrimSpace(activeElapsed) != "" {
					ui.Text(activeElapsed).
						Key("thread-subagent-working-elapsed-"+thID).
						Style(
							s.FontSize(sidebarStatusFontSize),
							s.FontWeight(GeneratedMetrics().Typography.VFWeightRegular),
							s.FontFeatures("tnum"),
							s.SingleLine(true),
							s.NoShrink(true),
							s.TextColor(s.Palette.TextMuted),
						)
				}
			})
	case client.SidebarTrailingSleeping:
		statusText("☾ "+m.SidebarBadgeSleeping(), m.SidebarBadgeSleeping(), s.Palette.TextMuted)
	case client.SidebarTrailingUnreadDone:
		doneCol := spec.Tokens.StatusDone
		doneTip := m.SidebarBadgeDone()
		ui.Box().Key("thread-done-circle-"+th.ID).
			AccessHidden(true).
			Tooltip(doneTip).
			Style(s.Width(15), s.Height(15), s.NoShrink(true)).
			Draw(func(p *ui.Painter, r ui.Rect) {
				drawSidebarDoneCheckCircle(p, r, doneCol)
			})
	case client.SidebarTrailingCompletedAge:
		if strings.TrimSpace(completedAge) != "" {
			el := ui.Text(completedAge).
				Key("thread-completed-age-"+th.ID).
				Style(
					s.FontSize(sidebarStatusFontSize),
					s.FontWeight(GeneratedMetrics().Typography.VFWeightRegular),
					s.FontFeatures("tnum"),
					s.SingleLine(true),
					s.NoShrink(true),
					s.TextColor(s.Palette.TextMuted),
				)
			if ts := th.effectiveCompletedAt(); !ts.IsZero() {
				el.Tooltip(ts.Local().Format("2006-01-02 15:04:05"))
			}
		}
	}
}

const sidebarHarnessStackMaxVisible = 3

func sidebarHarnessStackMetrics(baseSize float32) (chipSize, logoSize, stride float32) {
	if baseSize <= 0 {
		baseSize = 15
	}
	if baseSize < 15 {
		return 14, 9, 9
	}
	return 16, 10, 10
}

func sidebarHarnessStackWidth(count int, baseSize float32) float32 {
	if count <= 0 {
		return 0
	}
	if baseSize <= 0 {
		baseSize = 15
	}
	if count == 1 {
		return baseSize
	}
	vis := count
	if vis > sidebarHarnessStackMaxVisible {
		vis = sidebarHarnessStackMaxVisible
	}
	chipSize, _, stride := sidebarHarnessStackMetrics(baseSize)
	return chipSize + float32(vis-1)*stride
}

func (app *App) threadLastTurnHarnessTooltip(th *threadItem) string {
	if th == nil {
		return ""
	}
	harnesses := th.displayHarnesses()
	if len(harnesses) == 0 {
		return ""
	}
	eff := harnesses[0]
	_, mainLabel := harnessMarkAndShortName(eff)
	m := app.msgs()
	hasNextSwitch := th.Harness != "" && client.CanonicalHarnessKind(th.Harness) != client.CanonicalHarnessKind(eff)
	if len(harnesses) > 1 {
		others := make([]string, 0, len(harnesses)-1)
		for _, h := range harnesses[1:] {
			_, lbl := harnessMarkAndShortName(h)
			if lbl != "" {
				others = append(others, lbl)
			}
		}
		othersStr := strings.Join(others, ", ")
		if hasNextSwitch {
			_, nextLabel := harnessMarkAndShortName(th.Harness)
			return m.SidebarHarnessStackNextTooltip(mainLabel, othersStr, nextLabel)
		}
		return m.SidebarHarnessStackTooltip(mainLabel, othersStr)
	}
	if hasNextSwitch {
		_, nextLabel := harnessMarkAndShortName(th.Harness)
		return m.SidebarLastTurnHarnessNextTooltip(mainLabel, nextLabel)
	}
	return m.SidebarLastTurnHarnessTooltip(mainLabel)
}

func (app *App) renderSidebarLastTurnHarnessLogo(
	spec ThemeSpec,
	th *threadItem,
	keyPrefix string,
	size float32,
	isSelFn func() bool,
	unreadBadge sidebarHarnessUnreadBadge,
) {
	if th == nil {
		return
	}
	harnesses := th.displayHarnesses()
	if len(harnesses) == 0 {
		if unreadBadge.show {
			app.renderSidebarUnreadBadgeOverlay(spec, th.ID, unreadBadge, isSelFn, false)
		}
		return
	}
	if size <= 0 {
		size = 15
	}
	tip := app.threadLastTurnHarnessTooltip(th)
	if len(harnesses) == 1 {
		eff := harnesses[0]
		_, shortName := harnessMarkAndShortName(eff)
		renderSingle := func() {
			renderBrandLogo(protocol.ResolveHarnessBrand(eff), size).
				Key(keyPrefix+"-"+th.ID).
				Label(shortName).
				Tooltip(tip).
				Style(
					s.Dynamic(func() s.Attr {
						app.themeRev.Get()
						if isSelFn != nil && isSelFn() {
							return s.TextColor(s.Palette.Text)
						}
						return s.Of(
							s.TextColor(s.Palette.TextMuted),
							s.GroupHover(s.TextColor(s.Palette.Text)),
						)
					}),
				)
		}
		if !unreadBadge.show {
			renderSingle()
			return
		}
		ui.Box().
			Key(keyPrefix+"-wrap-"+th.ID).
			Style(
				s.Width(size),
				s.Height(size),
				s.NoShrink(true),
				s.Align(s.Center),
				s.Justify(s.Center),
			).
			Children(func() {
				renderSingle()
				app.renderSidebarUnreadBadgeOverlay(spec, th.ID, unreadBadge, isSelFn, true)
			})
		return
	}

	vis := harnesses
	if len(vis) > sidebarHarnessStackMaxVisible {
		vis = vis[:sidebarHarnessStackMaxVisible]
	}
	chipSize, logoSize, stride := sidebarHarnessStackMetrics(size)
	totalW := sidebarHarnessStackWidth(len(vis), size)

	ui.Box().
		Key(keyPrefix+"-"+th.ID).
		Tooltip(tip).
		Style(
			s.Width(totalW),
			s.Height(chipSize),
			s.NoShrink(true),
		).
		Children(func() {
			// Paint in reverse order so index 0 (the main session's harness) sits
			// leftmost and unobstructed on top of secondary overlapping icons.
			for i := len(vis) - 1; i >= 0; i-- {
				h := vis[i]
				idx := i
				_, shortName := harnessMarkAndShortName(h)
				leftPx := float32(idx) * stride
				ui.Box().
					Key(fmt.Sprintf("%s-%s-%d", keyPrefix, th.ID, idx)).
					Style(
						s.Position(s.Absolute),
						s.Left(leftPx),
						s.Top(0),
						s.Width(chipSize),
						s.Height(chipSize),
						s.Radius(999),
						s.Align(s.Center),
						s.Justify(s.Center),
						s.BorderWidth(1),
						s.Dynamic(func() s.Attr {
							app.themeRev.Get()
							spec := app.currentTheme()
							bg := spec.Tokens.TrayBg
							if idx == 0 {
								bg = spec.Tokens.CardBg
							}
							return s.Of(
								s.Background(bg),
								s.BorderColor(spec.Tokens.HairlineBorder),
							)
						}),
					).
					Children(func() {
						renderBrandLogo(protocol.ResolveHarnessBrand(h), logoSize).
							Label(shortName).
							Style(
								s.Dynamic(func() s.Attr {
									app.themeRev.Get()
									if idx == 0 || (isSelFn != nil && isSelFn()) {
										return s.TextColor(s.Palette.Text)
									}
									return s.Of(
										s.TextColor(s.Palette.TextMuted),
										s.GroupHover(s.TextColor(s.Palette.Text)),
									)
								}),
							)
					})
			}
			app.renderSidebarUnreadBadgeOverlay(spec, th.ID, unreadBadge, isSelFn, true)
		})
}

type settledRowContentKey struct {
	exists             bool
	title              string
	projectID          string
	projectName        string
	iconHash           string
	status             protocol.SessionStatus
	running            bool
	unread             bool
	muted              bool
	pinned             bool
	age                string
	completedAge       string
	harness            protocol.HarnessKind
	lastTurnHarness    protocol.HarnessKind
	usedHarnessesKey   string
	draftPreview       string
	parentSessionID    string
	parentLabel        string
	depth              int
	nestedUnderParent  bool
	hasNestedChildren  bool
	outerStemContinues bool
	isLastChild        bool
	shortcutSlot       int
	shortcutHint       string
	themeRev           uint64
	locale             string
	animate            bool
	reduceMotion       bool
}

func (app *App) renderSettledCompactRowByID(
	threadID string,
	shortcutSlots *ui.Memo[map[string]int],
	tree sidebarTreeLineSpec,
) {
	c := ui.Current()
	row := ui.Row().Key("settled-item-"+threadID).
		Group().
		Role(ui.RoleButton).
		Label(func() string {
			app.sidebarRev.Get()
			app.shellRev.Get()
			if th := app.threadByID(threadID); th != nil {
				return th.Title
			}
			return ""
		}).
		KeepFocus().
		TabStop(false).
		Style(
			s.Width(s.Fill),
			s.Padding(0, Space2, 0, Space2),
			s.Gap(0),
			s.Align(s.Stretch),
			s.Radius(RadiusMD),
			s.Cursor(s.CursorPointer),
			transitionSidebarRow().attr(),
			s.Dynamic(func() s.Attr {
				activeID := ensureString(&app.activeThreadIDSig).Get()
				app.themeRev.Get()
				app.shellRev.Get()
				spec := app.currentTheme()
				rowHover, rowSelected := app.effectiveSidebarRowStateBg(spec)
				rowPressed := app.effectiveSidebarRowPressedBg(spec)
				if activeID != "" && activeID == threadID {
					return s.Of(
						s.Background(rowSelected),
						s.Pressed(s.Scale(0.985)),
					)
				}
				return s.Of(
					s.Background(spec.Transparent),
					s.Hover(s.Background(rowHover)),
					s.Pressed(s.Background(rowPressed), s.Scale(0.985)),
				)
			}),
		)

	row.OnClick(func() {
		cur := app.threadByID(threadID)
		if cur == nil {
			return
		}
		if app.vimEnabled {
			app.returnToNormalFocus(vim.CtxSidebar)
		} else {
			app.prepareStandardModeThreadClick()
		}
		for pi, pg := range app.projects {
			if pg.ID == cur.ProjectID {
				app.selectedProjIdx = pi
				break
			}
		}
		wasSame := cur.ID == app.activeThreadID
		app.selectActiveThread(cur)
		if !app.vimEnabled && wasSame && app.vim.Context() != vim.CtxComposer {
			app.focusStandardComposerIfReady()
		}
	})
	app.attachThreadContextMenuByID(row, threadID)
	row.Children(func() {
		ui.DynamicOn(func() settledRowContentKey {
			app.sidebarRev.Get()
			app.shellRev.Get()
			app.sidebarAgeTickRev.Get()
			activeID := ensureString(&app.activeThreadIDSig).Get()
			themeRev := app.themeRev.Get()
			app.settingsRev.Get()
			var treeMeta client.SidebarTreeRowMeta
			if tree.metaFn != nil {
				ensureString(&app.sidebarQuery).Get()
				treeMeta = tree.metaFn()
			}
			th := app.threadByID(threadID)
			if th == nil {
				return settledRowContentKey{}
			}
			isActive := activeID != "" && activeID == th.ID
			draftPreview := app.threadDraftSnippet(th.ID, isActive)
			var slot int
			if shortcutSlots != nil {
				slot = shortcutSlots.Get()[threadID]
			} else {
				slot = app.sidebarShortcutSlotMap()[threadID]
			}
			hint, _ := app.sessionSlotShortcutHint(slot)
			iconHash, _ := app.resolveThreadProjectIcon(th)
			parentLabel := ""
			if strings.TrimSpace(th.ParentSessionID) != "" {
				_, parentLabel, _ = app.resolveParentThread(th)
			}
			completedAge := ""
			if th.Status != protocol.SessionStopped && !th.Unread && !th.Archived {
				completedAge = app.formatSidebarCompletedAge(th, app.now())
			}
			return settledRowContentKey{
				exists:             true,
				title:              th.Title,
				projectID:          th.ProjectID,
				projectName:        th.ProjectName,
				iconHash:           iconHash,
				status:             th.Status,
				running:            app.isThreadRunning(th),
				unread:             th.Unread,
				muted:              th.Muted,
				pinned:             th.Pinned,
				age:                th.Age,
				completedAge:       completedAge,
				harness:            th.Harness,
				lastTurnHarness:    th.effectiveLastTurnHarness(),
				usedHarnessesKey:   th.displayHarnessesKey(),
				draftPreview:       draftPreview,
				parentSessionID:    th.ParentSessionID,
				parentLabel:        parentLabel,
				depth:              treeMeta.Depth,
				nestedUnderParent:  treeMeta.NestedUnderParent,
				hasNestedChildren:  treeMeta.HasNestedChildren,
				outerStemContinues: treeMeta.OuterStemContinues,
				isLastChild:        treeMeta.IsLastBranch,
				shortcutSlot:       slot,
				shortcutHint:       hint,
				themeRev:           themeRev,
				locale:             app.effectiveLocale(),
				animate:            app.shouldAnimateThinkingIn(c),
				reduceMotion:       c != nil && c.Preferences().ReduceMotion,
			}
		}, func(k settledRowContentKey) {
			th := app.threadByID(threadID)
			if !k.exists || th == nil {
				return
			}
			spec := app.currentTheme()
			m := app.msgs()
			isSettledSelFn := func() bool {
				activeID := ensureString(&app.activeThreadIDSig).Get()
				return activeID != "" && activeID == threadID
			}
			innerCol := spec.Tokens.StatusPlan.Alpha(0.55)
			if k.nestedUnderParent {
				isLast := k.isLastChild
				lineCol := spec.Tokens.HairlineBorder
				ui.Box().Key("settled-tree-"+th.ID).
					AccessHidden(true).
					Style(s.Width(sidebarSubTreeIndentW), s.Height(s.Fill), s.NoShrink(true)).
					Draw(func(p *ui.Painter, r ui.Rect) {
						drawSidebarNestedTreeConnector(p, r, lineCol, innerCol, false, false, isLast)
					})
			}

			padV := float32(3)
			if k.nestedUnderParent {
				padV = SpaceHair
			}
			contentRow := ui.Row().Style(
				s.Grow(1),
				s.MinWidth(0),
				s.Align(s.Center),
				s.Gap(Space1),
				s.Padding(padV, 0),
			)
			if !k.nestedUnderParent && k.hasNestedChildren {
				contentRow.Draw(func(p *ui.Painter, r ui.Rect) {
					drawSidebarParentDownStub(p, r, innerCol, 18)
				})
			}
			contentRow.Children(func() {
				settledUnreadBadge := sidebarHarnessUnreadBadge{
					show:      app.threadStatusDot(th) == client.SessionCardDotCompletedUnread,
					keyPrefix: "settled-status-dot",
					label:     m.SidebarStatusDotCompletedUnread(),
					compact:   true,
				}
				app.renderSidebarShortcutBadgeReactive(th.ID, k.shortcutSlot)
				projName := strings.TrimSpace(th.ProjectName)
				if projName != "" {
					iconHash, iconB64 := app.resolveThreadProjectIcon(th)
					renderProjectBadge(spec, th.ProjectID, projName, iconHash, iconB64, 14, 14, 9, 1, 3)
				}
				app.renderSidebarLastTurnHarnessLogo(spec, th, "settled-last-harness", 13, isSettledSelFn, settledUnreadBadge)
				app.renderSidebarChildLineageBadge(spec, th, k.depth)
				if k.draftPreview != "" {
					ui.Text(m.SidebarDraftPrefix()).
						Key("settled-draft-prefix-"+th.ID).
						Tooltip(m.SidebarDraftPrefix()+" "+k.draftPreview).
						Style(
							s.FontSize(sidebarSettledTitleFontSize),
							s.FontWeight(GeneratedMetrics().Typography.VFWeightSemibold),
							s.SingleLine(true),
							s.NoShrink(true),
							s.TextColor(spec.Tokens.StatusFailed),
						)
				}
				settledTitle := ui.Text(th.Title).
					Style(
						s.FontSize(sidebarSettledTitleFontSize),
						s.FontWeight(GeneratedMetrics().Typography.VFWeightRegular),
						s.SingleLine(true),
						s.MinWidth(0),
						s.Grow(1),
						s.Dynamic(func() s.Attr {
							activeID := ensureString(&app.activeThreadIDSig).Get()
							if activeID != "" && activeID == threadID {
								return s.TextColor(s.Palette.Text)
							}
							return s.Of(
								s.TextColor(s.Palette.Text.Alpha(0.75)),
								s.GroupHover(s.TextColor(s.Palette.Text)),
							)
						}),
					)
				if k.draftPreview != "" {
					settledTitle.Tooltip(th.Title + " — " + m.SidebarDraftPrefix() + " " + k.draftPreview)
				}

				if th.Pinned {
					ui.Icon(iconPin).
						Key("settled-pinned-icon-"+th.ID).
						Role(ui.RoleImage).
						Label(m.SidebarBadgePinned()).
						Tooltip(m.SidebarBadgePinned()).
						Style(s.Width(10), s.Height(10), s.NoShrink(true), s.TextColor(s.Palette.Accent))
				}
				if th.Muted {
					ui.Icon(iconBellOff).
						Key("settled-muted-icon-"+th.ID).
						Role(ui.RoleImage).
						Label(m.SidebarBadgeMuted()).
						Tooltip(m.SidebarBadgeMuted()).
						Style(s.Width(10), s.Height(10), s.NoShrink(true), s.TextColor(s.Palette.TextMuted))
				}
				switch {
				case th.Status == protocol.SessionStopped:
					ui.Text("☾").
						Key("settled-sleeping-badge-"+th.ID).
						Role(ui.RoleStatus).
						Label(m.SidebarBadgeSleeping()).
						Tooltip(m.SidebarBadgeSleeping()).
						Style(s.FontSize(10), s.SingleLine(true), s.NoShrink(true), s.TextColor(s.Palette.TextMuted))
				case th.Unread:
					doneCol := spec.Tokens.StatusDone
					doneTip := m.SidebarBadgeDone()
					ui.Box().Key("settled-done-circle-"+th.ID).
						AccessHidden(true).
						Tooltip(doneTip).
						Style(s.Width(13), s.Height(13), s.NoShrink(true)).
						Draw(func(p *ui.Painter, r ui.Rect) {
							drawSidebarDoneCheckCircle(p, r, doneCol)
						})
				case strings.TrimSpace(k.completedAge) != "":
					el := ui.Text(k.completedAge).
						Key("settled-completed-age-"+th.ID).
						Style(
							s.FontSize(10),
							s.FontWeight(GeneratedMetrics().Typography.VFWeightRegular),
							s.FontFeatures("tnum"),
							s.SingleLine(true),
							s.NoShrink(true),
							s.TextColor(s.Palette.TextMuted),
						)
					if ts := th.effectiveCompletedAt(); !ts.IsZero() {
						el.Tooltip(ts.Local().Format("2006-01-02 15:04:05"))
					}
				}
			})
		})
	})
}

func (app *App) attachThreadContextMenuByID(row ui.Element, threadID string) {
	if threadID == "" {
		return
	}
	row.ContextMenu(func(menu *ui.Menu) {
		target := app.threadByID(threadID)
		if target == nil {
			return
		}
		m := app.msgs()
		resolveLatest := func() *threadItem {
			if cur := app.threadByID(threadID); cur != nil {
				return cur
			}
			return target
		}

		menu.Item(m.SessionActionRename()).
			ID("ctx-session-rename").
			OnClick(func() {
				app.selectActiveThread(resolveLatest())
				app.startInlineThreadRename()
			})

		pinLabel := m.SessionActionPin()
		pinIcon := iconPin
		if target.Pinned {
			pinLabel = m.SessionActionUnpin()
			pinIcon = iconPinOff
		}
		pinItem := menu.Item(pinLabel).
			ID("ctx-session-pin").
			OnClick(func() {
				cur := resolveLatest()
				app.setThreadPinned(cur, !cur.Pinned)
			})
		if ic := menuIconFor(pinIcon); ic != nil {
			pinItem.Icon(ic)
		}

		sleepItem := menu.Item(m.SessionActionSleep()).
			ID("ctx-session-sleep").
			Disabled(target.Status == protocol.SessionStopped).
			OnClick(func() {
				app.sleepThread(resolveLatest())
			})
		if ic := menuIconFor(iconMoon); ic != nil {
			sleepItem.Icon(ic)
		}

		unreadLabel := m.SessionActionMarkUnread()
		if target.Unread {
			unreadLabel = m.SessionActionMarkRead()
		}
		unreadItem := menu.Item(unreadLabel).
			ID("ctx-session-unread").
			OnClick(func() {
				cur := resolveLatest()
				app.setThreadUnread(cur, !cur.Unread)
			})
		if ic := menuIconFor(iconBell); ic != nil {
			unreadItem.Icon(ic)
		}

		muteLabel := m.SessionActionMute()
		if target.Muted {
			muteLabel = m.SessionActionUnmute()
		}
		muteItem := menu.Item(muteLabel).
			ID("ctx-session-mute").
			OnClick(func() {
				cur := resolveLatest()
				app.setThreadMuted(cur, !cur.Muted)
			})
		if ic := menuIconFor(iconBellOff); ic != nil {
			muteItem.Icon(ic)
		}

		archiveItem := menu.Item(m.SessionActionArchive()).
			ID("ctx-session-archive").
			OnClick(func() {
				app.archiveThread(resolveLatest(), true)
			})
		if ic := menuIconFor(iconArchive); ic != nil {
			archiveItem.Icon(ic)
		}

		if app.hasSessionDraft(target.ID) {
			discardItem := menu.Item(m.SidebarDraftDiscard()).
				ID("ctx-session-discard-draft").
				OnClick(func() {
					app.discardSessionDraft(target.ID)
				})
			if ic := menuIconFor(iconTrash2); ic != nil {
				discardItem.Icon(ic)
			}
		}

		menu.Separator()

		delItem := menu.Item(m.SessionActionDelete()).
			ID("ctx-session-delete").
			Danger().
			Shortcut(ui.Cmd|ui.Shift, ui.KeyBackspace).
			OnClick(func() {
				app.requestDeleteThread(resolveLatest())
			})
		if ic := menuIconFor(iconTrash2); ic != nil {
			delItem.Icon(ic)
		}
	})
}

type projectDragPayload struct {
	ProjectID string
	HostID    string
}

func (app *App) renderProjectGroupByID(projID string, shortcutSlots *ui.Memo[map[string]int]) {
	resolveProj := func() (int, *projectGroup) {
		for i, pg := range app.projects {
			if pg != nil && pg.ID == projID {
				return i, pg
			}
		}
		return -1, nil
	}

	isSelectedProjFn := func() bool {
		projIdx, pg := resolveProj()
		return pg != nil && app.activeThread() == nil && projIdx == app.activeProjectIndex()
	}

	visibleProjectThreads := func() []*threadItem {
		hasQuery := strings.TrimSpace(ensureString(&app.sidebarQuery).Peek()) != ""
		_, pg := resolveProj()
		if pg == nil {
			return nil
		}
		if !hasQuery {
			unpinnedThreads := app.unpinnedThreadsForProject(pg)
			out := make([]*threadItem, 0, len(unpinnedThreads))
			seen := make(map[string]bool, len(unpinnedThreads))
			for _, th := range unpinnedThreads {
				if th == nil || th.ID == "" || th.Ephemeral || seen[th.ID] {
					continue
				}
				seen[th.ID] = true
				out = append(out, th)
			}
			return out
		}
		out := make([]*threadItem, 0, len(pg.Threads))
		seen := make(map[string]bool, len(pg.Threads))
		for _, th := range pg.Threads {
			if th == nil || th.ID == "" || th.Pinned || th.Ephemeral || seen[th.ID] {
				continue
			}
			if app.indexOfThread(th.ID) >= 0 {
				seen[th.ID] = true
				out = append(out, th)
			}
		}
		sortThreadsByOrder(out, client.NormalizeSidebarSortOrder(app.sidebarSort))
		return orderThreadsWithChildren(out)
	}

	canAcceptProjectDrop := func(v projectDragPayload) (*projectGroup, bool) {
		if v.ProjectID == "" || v.ProjectID == projID {
			return nil, false
		}
		_, pg := resolveProj()
		if pg == nil {
			return nil, false
		}
		if normalizeSidebarHostID(v.HostID) != normalizeSidebarHostID(pg.HostID) {
			return nil, false
		}
		return pg, true
	}

	projCol := ui.Column().Key("proj-"+projID).Style(s.Width(s.Fill), s.Gap(0))
	projCol.OnDragOver(func(v projectDragPayload, over bool) {
		if !over {
			if app.projectDropTargetID == projID {
				app.projectDropTargetID = ""
				app.projectDropAfter = false
				app.notifySidebar()
			}
			return
		}
		if _, ok := canAcceptProjectDrop(v); !ok && app.projectDropTargetID == projID {
			app.projectDropTargetID = ""
			app.projectDropAfter = false
			app.notifySidebar()
		}
	})
	projCol.OnDragMove(func(v projectDragPayload, at ui.Point) {
		if _, ok := canAcceptProjectDrop(v); !ok {
			if app.projectDropTargetID == projID {
				app.projectDropTargetID = ""
				app.projectDropAfter = false
				app.notifySidebar()
			}
			return
		}
		bounds := projCol.Bounds()
		insertAfter := bounds.H > 0 && at.Y >= bounds.Y+bounds.H/2
		if app.projectDropTargetID != projID || app.projectDropAfter != insertAfter {
			app.projectDropTargetID = projID
			app.projectDropAfter = insertAfter
			app.notifySidebar()
		}
	})
	projCol.OnDrop(func(v projectDragPayload, at ui.Point) {
		wasTarget := app.projectDropTargetID != ""
		app.projectDropTargetID = ""
		app.projectDropAfter = false
		pg, ok := canAcceptProjectDrop(v)
		if !ok {
			if wasTarget {
				app.notifySidebar()
			}
			return
		}
		bounds := projCol.Bounds()
		insertAfter := bounds.H > 0 && at.Y >= bounds.Y+bounds.H/2
		if !app.reorderProjectRelative(pg.HostID, v.ProjectID, projID, insertAfter) && wasTarget {
			app.notifySidebar()
		}
	})

	projCol.Children(func() {
		ui.Show(func() bool {
			app.sidebarRev.Get()
			return app.projectDropTargetID == projID && !app.projectDropAfter
		}, func() {
			ui.Box().Key("proj-drop-top-"+projID).
				AccessHidden(true).
				PassThrough(true).
				Style(
					s.Position(s.Absolute),
					s.Left(Space1),
					s.Right(Space1),
					s.Top(0),
					s.Height(2),
					s.Radius(1),
					s.ZIndex(4),
					s.Background(s.Palette.Accent),
				)
		})
		ui.Row().Style(s.Width(s.Fill), s.Padding(SpaceHair, 0), s.Align(s.Center), s.Gap(Space1)).Children(func() {
			hdrRow := ui.Row().Key("proj-toggle-"+projID).
				Group().
				Role(ui.RoleButton).
				Label(func() string {
					app.sidebarRev.Get()
					app.shellRev.Get()
					if _, pg := resolveProj(); pg != nil {
						return pg.Name
					}
					return ""
				}).
				Tooltip(func() string {
					app.sidebarRev.Get()
					app.shellRev.Get()
					_, pg := resolveProj()
					if pg == nil || len(app.hostProjectIDsInOrder(pg.HostID)) < 2 {
						return ""
					}
					return app.msgs().ProjectDragReorderHint()
				}).
				KeepFocus().
				TabStop(false).
				Style(
					s.Grow(1),
					s.MinWidth(0),
					s.Padding(3, Space1),
					s.Gap(SpaceTight),
					s.Radius(RadiusMD),
					s.Align(s.Center),
					s.Cursor(s.CursorPointer),
					transitionInteractiveColors().attr(),
					s.Dynamic(func() s.Attr {
						ensureString(&app.activeThreadIDSig).Get()
						app.sidebarRev.Get()
						app.shellRev.Get()
						app.themeRev.Get()
						spec := app.currentTheme()
						rowHover, rowSelected := app.effectiveSidebarRowStateBg(spec)
						rowPressed := app.effectiveSidebarRowPressedBg(spec)
						var bgAttr s.Attr
						if isSelectedProjFn() {
							bgAttr = s.Background(rowSelected)
						} else {
							bgAttr = s.Of(
								s.Hover(s.Background(rowHover)),
								s.Pressed(s.Background(rowPressed)),
							)
						}
						if app.draggingProjectID == projID {
							return s.Of(bgAttr, s.Opacity(0.5))
						}
						return s.Of(bgAttr, s.Opacity(1))
					}),
				)

			hdrRow.DragFrom(func() any {
				_, pg := resolveProj()
				if pg == nil || len(app.hostProjectIDsInOrder(pg.HostID)) < 2 {
					return nil
				}
				return projectDragPayload{
					ProjectID: projID,
					HostID:    pg.HostID,
				}
			})
			hdrRow.OnDragging(func(active bool) {
				changed := false
				if active {
					if app.draggingProjectID != projID {
						app.draggingProjectID = projID
						changed = true
					}
				} else {
					if app.draggingProjectID == projID {
						app.draggingProjectID = ""
						changed = true
					}
					if app.projectDropTargetID != "" || app.projectDropAfter {
						app.projectDropTargetID = ""
						app.projectDropAfter = false
						changed = true
					}
				}
				if changed {
					app.notifySidebar()
				}
			})
			hdrRow.ContextMenu(func(menu *ui.Menu) {
				_, pg := resolveProj()
				if pg == nil {
					return
				}
				ids := app.hostProjectIDsInOrder(pg.HostID)
				idx := slices.Index(ids, projID)
				canMoveUp := idx > 0
				canMoveDown := idx >= 0 && idx < len(ids)-1
				m := app.msgs()

				menu.Item(m.ProjectActionMoveUp()).
					ID("ctx-project-move-up").
					Disabled(!canMoveUp).
					OnClick(func() {
						app.moveProjectByDelta(projID, -1)
					})

				menu.Item(m.ProjectActionMoveDown()).
					ID("ctx-project-move-down").
					Disabled(!canMoveDown).
					OnClick(func() {
						app.moveProjectByDelta(projID, 1)
					})

				menu.Separator()

				menu.Item(m.ProjectActionMoveTop()).
					ID("ctx-project-move-top").
					Disabled(!canMoveUp).
					OnClick(func() {
						app.moveProjectToTop(projID)
					})
			})

			hdrRow.OnClick(func() {
				projIdx, pg := resolveProj()
				if pg == nil {
					return
				}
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
				app.renderReactiveProjectGroupBadge(projID, 20, 20, 9)

				ui.Text(func() string {
					app.sidebarRev.Get()
					app.shellRev.Get()
					hasQuery := strings.TrimSpace(ensureString(&app.sidebarQuery).Get()) != ""
					_, pg := resolveProj()
					if pg == nil {
						return ""
					}
					if !hasQuery && app.collapsedProjects[pg.ID] {
						return "▸ " + pg.Name
					}
					return pg.Name
				}).Style(
					s.FontSize(sidebarProjectHeaderSize),
					s.FontWeight(GeneratedMetrics().Typography.VFWeightSemibold),
					s.SingleLine(true),
					s.MinWidth(0),
					s.TextColor(func() s.Color {
						ensureString(&app.activeThreadIDSig).Get()
						app.sidebarRev.Get()
						app.shellRev.Get()
						hasQuery := strings.TrimSpace(ensureString(&app.sidebarQuery).Get()) != ""
						_, pg := resolveProj()
						if pg != nil && !hasQuery && app.collapsedProjects[pg.ID] && !isSelectedProjFn() {
							return s.Palette.TextMuted
						}
						return s.Palette.Text
					}),
					s.GroupHover(s.TextColor(s.Palette.Text)),
					s.Grow(1),
				)

				ui.Text(func() string {
					app.sidebarRev.Get()
					app.shellRev.Get()
					hasQuery := strings.TrimSpace(ensureString(&app.sidebarQuery).Get()) != ""
					_, pg := resolveProj()
					if pg == nil {
						return "0"
					}
					cnt := 0
					for _, th := range pg.Threads {
						if th == nil || th.Pinned || th.Ephemeral {
							continue
						}
						if !hasQuery || app.indexOfThread(th.ID) >= 0 {
							cnt++
						}
					}
					return fmt.Sprintf("%d", cnt)
				}).Key("proj-count-"+projID).
					Style(s.FontSize(11), s.FontFeatures("tnum"), s.SingleLine(true), s.NoShrink(true), s.TextColor(s.Palette.TextMuted)).
					ContentTransition(contentTransitionNumeric())
			})
			newBtn := ui.ButtonBase().Key("new-thread-"+projID).
				Group().
				Label(func() string {
					app.shellRev.Get()
					app.themeRev.Get()
					return app.msgs().SidebarNewThread()
				}).
				Tooltip(func() string {
					app.shellRev.Get()
					app.themeRev.Get()
					return app.msgs().SidebarNewThread()
				}).
				KeepFocus().
				Disabled(func() bool {
					app.sidebarRev.Get()
					app.shellRev.Get()
					return app.sessionCreateInFlight
				}).
				Style(
					s.NoShrink(true),
					s.Radius(RadiusSM),
					s.Cursor(s.CursorPointer),
					s.Width(22),
					s.Height(22),
					s.Dynamic(func() s.Attr {
						app.themeRev.Get()
						app.shellRev.Get()
						rowHover, _ := app.effectiveSidebarRowStateBg(app.currentTheme())
						return s.Of(s.Hover(s.Background(rowHover)), s.Pressed(s.Background(rowHover)))
					}),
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
					projIdx, pg := resolveProj()
					if pg == nil {
						return
					}
					if app.collapsedProjects != nil {
						app.collapsedProjects[pg.ID] = false
					}
					app.createNewThread(projIdx)
					app.notifySidebar()
				}
			})
		})

		ui.Show(func() bool {
			app.sidebarRev.Get()
			app.shellRev.Get()
			hasQuery := strings.TrimSpace(ensureString(&app.sidebarQuery).Get()) != ""
			_, pg := resolveProj()
			if pg == nil {
				return false
			}
			return hasQuery || !app.collapsedProjects[pg.ID]
		}, func() {
			ui.Column().Key("proj-threads-"+projID).
				Style(s.Width(s.Fill), s.Gap(0), transitionDisclosureBody().attr()).
				Children(func() {
					ui.Show(func() bool {
						app.sidebarRev.Get()
						app.shellRev.Get()
						return app.projectNewDraftMatchesQuery(projID, ensureString(&app.sidebarQuery).Get())
					}, func() {
						app.renderProjectNewDraftRow(projID, true, true, func() bool {
							return len(visibleProjectThreads()) == 0
						})
					})
					ui.Show(func() bool {
						app.sidebarRev.Get()
						app.shellRev.Get()
						hasQuery := strings.TrimSpace(ensureString(&app.sidebarQuery).Get()) != ""
						if hasQuery {
							return false
						}
						_, pg := resolveProj()
						return pg != nil && len(app.unpinnedThreadsForProject(pg)) == 0 && !app.hasProjectNewDraft(pg.ID)
					}, func() {
						ui.Row().Key("proj-empty-"+projID).
							Style(s.Width(s.Fill), s.Padding(SpaceTight, Space2, SpaceTight, sidebarTreeConnectorW), s.Gap(SpaceTight), s.Align(s.Center)).
							Children(func() {
								ui.Text(func() string {
									app.shellRev.Get()
									return app.msgs().SidebarProjectEmptyThreads()
								}).
									Style(s.FontSize(sidebarMetaFontSize), s.SingleLine(true), s.MinWidth(0), s.TextColor(s.Palette.TextMuted), s.Grow(1))
							})
					}, func() {
						ui.For(func() []string {
							app.sidebarRev.Get()
							app.shellRev.Get()
							ensureString(&app.sidebarQuery).Get()
							return threadIDsOf(visibleProjectThreads())
						}, func(id string) string {
							return id
						}, func(threadID string) {
							app.renderThreadRowByID(threadID, false, true, shortcutSlots, sidebarTreeLineSpec{
								enabled: true,
								metaFn: func() client.SidebarTreeRowMeta {
									threads := visibleProjectThreads()
									if meta, ok := buildThreadTreeMeta(threads)[threadID]; ok {
										return meta
									}
									return client.SidebarTreeRowMeta{IsLastBranch: true}
								},
							})
						})
					})
				})
		})
		ui.Show(func() bool {
			app.sidebarRev.Get()
			return app.projectDropTargetID == projID && app.projectDropAfter
		}, func() {
			ui.Box().Key("proj-drop-bottom-"+projID).
				AccessHidden(true).
				PassThrough(true).
				Style(
					s.Position(s.Absolute),
					s.Left(Space1),
					s.Right(Space1),
					s.Bottom(0),
					s.Height(2),
					s.Radius(1),
					s.ZIndex(4),
					s.Background(s.Palette.Accent),
				)
		})
	})
}

func (app *App) renderSidebarDraftsSection() {
	ui.Show(func() bool {
		app.sidebarRev.Get()
		app.shellRev.Get()
		ensureString(&app.sidebarQuery).Get()
		return len(app.visibleProjectNewDraftIDs()) > 0
	}, func() {
		ui.Column().Key("sidebar-drafts-section").
			Style(s.Width(s.Fill), s.Gap(Space1)).
			Children(func() {
				ui.Row().Key("sidebar-drafts-header").
					Style(s.Width(s.Fill), s.Padding(SpaceHair, Space2), s.Gap(Space1), s.Align(s.Center)).
					Children(func() {
						ui.Text(func() string {
							app.shellRev.Get()
							return app.msgs().SidebarDraftSection()
						}).Style(
							s.FontSize(11),
							s.FontWeight(GeneratedMetrics().Typography.VFWeightSemibold),
							s.SingleLine(true),
							s.TextColor(s.Palette.TextMuted),
						)
						ui.Text(func() string {
							app.sidebarRev.Get()
							app.shellRev.Get()
							ensureString(&app.sidebarQuery).Get()
							return fmt.Sprintf("%d", len(app.visibleProjectNewDraftIDs()))
						}).Key("sidebar-drafts-count").
							Style(s.FontSize(11), s.FontFeatures("tnum"), s.SingleLine(true), s.NoShrink(true), s.TextColor(s.Palette.TextMuted))
					})
				ui.For(func() []string {
					app.sidebarRev.Get()
					app.shellRev.Get()
					ensureString(&app.sidebarQuery).Get()
					return app.visibleProjectNewDraftIDs()
				}, func(id string) string {
					return id
				}, func(projID string) {
					app.renderProjectNewDraftRow(projID, false, false, nil)
				})
			})
	})
}

type projectNewDraftRowKey struct {
	exists          bool
	projectName     string
	iconHash        string
	harness         protocol.HarnessKind
	branch          string
	isMainWT        bool
	draftPreview    string
	isActiveDraft   bool
	omitProjectLine bool
	hasTreeLine     bool
	isLastBranch    bool
	themeRev        uint64
	locale          string
}

func (app *App) renderProjectNewDraftRow(
	projID string,
	omitProjectLine bool,
	hasTreeLine bool,
	isLastBranchFn func() bool,
) {
	isActiveDraftFn := func() bool {
		activeID := ensureString(&app.activeThreadIDSig).Get()
		app.sidebarRev.Get()
		app.shellRev.Get()
		return app.draftProjectMode && activeID == "" && app.currentDraftProjectID() == projID
	}

	rowLayoutAttrs := []s.Attr{
		s.Width(s.Fill),
		s.Radius(RadiusLG),
		s.Cursor(s.CursorPointer),
		transitionSidebarRow().attr(),
		s.Gap(0),
		s.Align(s.Stretch),
	}
	if hasTreeLine {
		rowLayoutAttrs = append(rowLayoutAttrs, s.Padding(0, Space2, 0, 0))
	} else {
		rowLayoutAttrs = append(rowLayoutAttrs, s.Padding(0, Space2, 0, Space2))
	}
	rowLayoutAttrs = append(rowLayoutAttrs,
		s.Dynamic(func() s.Attr {
			app.themeRev.Get()
			app.shellRev.Get()
			spec := app.currentTheme()
			rowHover, rowSelected := app.effectiveSidebarRowStateBg(spec)
			rowPressed := app.effectiveSidebarRowPressedBg(spec)
			if isActiveDraftFn() {
				return s.Of(
					s.Background(rowSelected),
					s.Pressed(s.Scale(0.985)),
				)
			}
			return s.Of(
				s.Background(spec.Transparent),
				s.Hover(s.Background(rowHover)),
				s.Pressed(s.Background(rowPressed), s.Scale(0.985)),
			)
		}),
	)

	row := ui.Row().Key("proj-draft-"+projID).
		Group().
		Role(ui.RoleButton).
		Label(func() string {
			app.sidebarRev.Get()
			app.shellRev.Get()
			return app.msgs().SidebarNewThread()
		}).
		KeepFocus().
		TabStop(false).
		Style(rowLayoutAttrs...)

	row.OnClick(func() {
		if app.vimEnabled {
			app.returnToNormalFocus(vim.CtxSidebar)
		} else {
			app.prepareStandardModeThreadClick()
		}
		for pi, pg := range app.projects {
			if pg != nil && pg.ID == projID {
				app.openDraftProjectMode(pi)
				break
			}
		}
	})
	row.ContextMenu(func(menu *ui.Menu) {
		m := app.msgs()
		discardItem := menu.Item(m.SidebarDraftDiscard()).
			ID("ctx-project-draft-discard").
			Danger().
			OnClick(func() {
				app.discardProjectNewDraft(projID)
			})
		if ic := menuIconFor(iconTrash2); ic != nil {
			discardItem.Icon(ic)
		}
	})

	row.Children(func() {
		ui.DynamicOn(func() projectNewDraftRowKey {
			app.sidebarRev.Get()
			app.shellRev.Get()
			activeID := ensureString(&app.activeThreadIDSig).Get()
			themeRev := app.themeRev.Get()
			app.settingsRev.Get()
			pg := app.projectByID(projID)
			if pg == nil || !app.hasProjectNewDraft(projID) {
				return projectNewDraftRowKey{}
			}
			entry := app.projectNewDrafts[projID]
			isActive := app.draftProjectMode && activeID == "" && app.currentDraftProjectID() == projID
			harness := entry.Harness
			if !app.isKnownStructuredHarness(harness) {
				harness = app.resolveNewThreadHarness(pg.HostID)
			}
			branch := strings.TrimSpace(entry.WorktreeBranch)
			if branch == "" {
				branch = strings.TrimSpace(pg.DefaultBranch)
			}
			if branch == "" {
				branch = "main"
			}
			isMainWT := !entry.CreateWorktree && strings.TrimSpace(entry.WorktreeID) == ""
			isLast := true
			if isLastBranchFn != nil {
				ensureString(&app.sidebarQuery).Get()
				isLast = isLastBranchFn()
			}
			return projectNewDraftRowKey{
				exists:          true,
				projectName:     pg.Name,
				iconHash:        pg.IconHash,
				harness:         harness,
				branch:          branch,
				isMainWT:        isMainWT,
				draftPreview:    app.projectNewDraftSnippet(projID, isActive),
				isActiveDraft:   isActive,
				omitProjectLine: omitProjectLine,
				hasTreeLine:     hasTreeLine,
				isLastBranch:    isLast,
				themeRev:        themeRev,
				locale:          app.effectiveLocale(),
			}
		}, func(k projectNewDraftRowKey) {
			if !k.exists {
				return
			}
			pg := app.projectByID(projID)
			if pg == nil {
				return
			}
			spec := app.currentTheme()
			m := app.msgs()
			iconSize := float32(15)
			branchPadLeft := iconSize + Space1

			if k.hasTreeLine {
				lineCol := spec.Tokens.HairlineBorder
				isLast := k.isLastBranch
				ui.Box().Key("proj-draft-tree-"+projID).
					AccessHidden(true).
					Style(s.Width(sidebarTreeConnectorW), s.Height(s.Fill), s.NoShrink(true)).
					Draw(func(p *ui.Painter, r ui.Rect) {
						drawSidebarTreeConnector(p, r, lineCol, isLast)
					})
			}

			ui.Row().Style(
				s.Grow(1),
				s.MinWidth(0),
				s.Align(s.Center),
				s.Gap(Space1),
				s.Padding(SpaceTight, 0),
			).Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
					if !k.omitProjectLine {
						ui.Row().Style(s.Width(s.Fill), s.Gap(Space1), s.Align(s.Center)).Children(func() {
							renderProjectBadge(spec, pg.ID, pg.Name, pg.IconHash, pg.IconPNGBase64, 16, 16, 9, 1, 4)
							ui.Text(pg.Name).Style(
								s.FontSize(sidebarMetaFontSize),
								s.FontWeight(GeneratedMetrics().Typography.VFWeightRegular),
								s.SingleLine(true),
								s.MinWidth(0),
								s.TextColor(s.Palette.TextMuted),
								s.Grow(1),
							)
						})
					}
					// Title row: harness logo + "New thread"
					ui.Row().Style(s.Width(s.Fill), s.Gap(Space1), s.Align(s.Center)).Children(func() {
						_, shortName := harnessMarkAndShortName(k.harness)
						renderBrandLogo(protocol.ResolveHarnessBrand(k.harness), iconSize).
							Key("proj-draft-harness-"+projID).
							Label(shortName).
							Style(
								s.NoShrink(true),
								s.Dynamic(func() s.Attr {
									app.themeRev.Get()
									if isActiveDraftFn() {
										return s.TextColor(s.Palette.Text)
									}
									return s.Of(
										s.TextColor(s.Palette.TextMuted),
										s.GroupHover(s.TextColor(s.Palette.Text)),
									)
								}),
							)
						ui.Text(m.SidebarNewThread()).Style(
							s.FontSize(sidebarTitleFontSize),
							s.FontWeight(sidebarTitleFontWeight(false)),
							s.SingleLine(true),
							s.MinWidth(0),
							s.Grow(1),
							s.Dynamic(func() s.Attr {
								if isActiveDraftFn() {
									return s.TextColor(s.Palette.Text)
								}
								return s.Of(
									s.TextColor(s.Palette.Text.Alpha(0.88)),
									s.GroupHover(s.TextColor(s.Palette.Text)),
								)
							}),
						)
					})
					// Draft preview line (when not currently active in draftProjectMode)
					if k.draftPreview != "" {
						ui.Row().
							Key("proj-draft-preview-"+projID).
							Style(s.Width(s.Fill), s.Padding(0, 0, 0, branchPadLeft), s.Gap(Space1), s.Align(s.Center)).
							Children(func() {
								ui.Text(m.SidebarDraftPrefix()).
									Style(
										s.FontSize(sidebarMetaFontSize),
										s.FontWeight(GeneratedMetrics().Typography.VFWeightSemibold),
										s.SingleLine(true),
										s.NoShrink(true),
										s.TextColor(spec.Tokens.StatusFailed),
									)
								ui.Text(k.draftPreview).
									Style(
										s.FontSize(sidebarMetaFontSize),
										s.FontWeight(GeneratedMetrics().Typography.VFWeightRegular),
										s.SingleLine(true),
										s.Ellipsis("…"),
										s.MinWidth(0),
										s.Grow(1),
										s.TextColor(s.Palette.TextMuted),
									)
							})
					}
					// Branch line
					ui.Row().Style(s.Width(s.Fill), s.Padding(0, 0, 0, branchPadLeft), s.Gap(Space1), s.Align(s.Center)).Children(func() {
						ui.Icon(worktreeIcon(k.isMainWT)).Style(s.Width(12), s.Height(12), s.NoShrink(true), s.TextColor(s.Palette.TextMuted))
						ui.Text(k.branch).
							Style(
								s.FontSize(sidebarMetaFontSize),
								s.FontWeight(GeneratedMetrics().Typography.VFWeightRegular),
								s.SingleLine(true),
								s.MinWidth(0),
								s.TextColor(s.Palette.TextMuted),
								s.Grow(1),
							).
							TruncateMiddle()
					})
				})
			})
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
		if app.threadNeedsAttention(th) {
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
func (app *App) renderSidebarChildLineageBadge(spec ThemeSpec, th *threadItem, depth int) {
	if th == nil || strings.TrimSpace(th.ParentSessionID) == "" {
		return
	}
	m := app.msgs()
	_, parentLabel, _ := app.resolveParentThread(th)
	fromText := m.ThreadParentBadge(parentLabel)
	a11yLabel := m.SidebarChildBadge() + " · " + fromText

	detachedOrDeep := depth != 1
	displayLabel := m.SidebarChildBadge()
	if detachedOrDeep {
		displayLabel = fromText
	}

	containerAttrs := []s.Attr{
		s.Align(s.Center),
		s.Gap(2),
		s.NoShrink(true),
		s.Padding(1, 5),
		s.Radius(RadiusSM),
		s.Background(spec.Tokens.StatusPlan.Alpha(0.12)),
		s.BorderWidth(1),
		s.BorderColor(spec.Tokens.StatusPlan.Alpha(0.30)),
	}
	if detachedOrDeep {
		containerAttrs = append(containerAttrs, s.MaxWidth(150))
	}

	ui.Row().
		Key("child-lineage-badge-"+th.ID).
		Role(ui.RoleStatus).
		Label(a11yLabel).
		Tooltip(a11yLabel).
		Style(containerAttrs...).
		Children(func() {
			ui.Text("↳").
				Style(
					s.FontSize(10),
					s.FontWeight(600),
					s.SingleLine(true),
					s.NoShrink(true),
					s.TextColor(spec.Tokens.StatusPlan),
				)
			labelAttrs := []s.Attr{
				s.FontSize(10),
				s.FontWeight(600),
				s.SingleLine(true),
				s.MinWidth(0),
				s.TextColor(spec.Tokens.StatusPlan),
			}
			if detachedOrDeep {
				labelAttrs = append(labelAttrs, s.MaxWidth(140))
			}
			lbl := ui.Text(displayLabel).Style(labelAttrs...)
			if detachedOrDeep {
				lbl.TruncateMiddle()
			}
		})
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
