package gui

import (
	"context"
	"fmt"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/vim"
)

func (app *App) openSidebarHostMenu() {
	if app.securityAlert != nil || ensureBool(&app.projectModalOpen).Peek() || app.settingsOpen {
		return
	}
	if ensureBool(&app.sidebarHostPanelOpen).Peek() {
		app.closeSidebarHostMenu()
		return
	}
	wasOverlay := app.vim != nil && app.vim.Mode() == vim.ModeOverlay
	app.closeComposerNonModalPopovers()
	ensureBool(&app.peekOverlayOpen).Set(false)
	ensureBool(&app.usageQuotasDrawerOpen).Set(false)
	app.closeAttachMenu()
	app.resetNewThreadProjectPickerForDismiss()
	ensureBool(&app.sidebarGroupMenuOpen).Set(false)
	ensureBool(&app.pickerOpen).Set(false)
	app.commandOpen = false
	ensureBool(&app.remoteModalOpen).Set(false)
	ensureBool(&app.archivedModalOpen).Set(false)
	if wasOverlay {
		app.returnToNormalFocus(vim.CtxSidebar)
	}
	ensureBool(&app.sidebarHostPanelOpen).Set(true)
	app.notifySidebar()
	app.notifyOverlay()
}

func (app *App) closeSidebarHostMenu() {
	ensureBool(&app.sidebarHostPanelOpen).Set(false)
	app.notifySidebar()
	app.notifyOverlay()
}

func (app *App) toggleSidebarHostMenu() {
	if ensureBool(&app.sidebarHostPanelOpen).Peek() {
		app.closeSidebarHostMenu()
		return
	}
	app.openSidebarHostMenu()
}

func (app *App) localizedHostSwitcherName(name, hostID string, isLocal bool) string {
	trimmed := strings.TrimSpace(name)
	if isLocal && (trimmed == "" ||
		strings.EqualFold(trimmed, "local") ||
		strings.EqualFold(trimmed, "localhost") ||
		trimmed == "host-local") {
		return app.msgs().SidebarHostLocal()
	}
	if trimmed != "" {
		return trimmed
	}
	return strings.TrimSpace(hostID)
}

func (app *App) renderSidebarHostHeaderSwitcher(isCompact func() bool) {
	c := ui.Current()
	reg := app.vim.Registry()
	open := ensureBool(&app.sidebarHostPanelOpen)
	onSignalFall(open, func() {
		app.notifySidebar()
		app.notifyOverlay()
	})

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
			return hs.Phase == client.PhaseLive || (hs.Host.Connected && !client.IsHostPhaseConnectingOrSyncing(hs.Phase))
		}
		if len(app.hosts) == 0 {
			return e.Connected || e.IsLocal
		}
		return e.Connected
	}

	computeSummary := func() ([]client.SidebarHostScopeEntry, client.HostSwitcherSummary) {
		entries := app.sidebarHostScopeEntries()
		return entries, client.BuildHostSwitcherSummary(entries, app.hosts, app.sidebarHostFilter)
	}

	primaryTitle := func() string {
		app.sidebarRev.Get()
		app.shellRev.Get()
		_, sum := computeSummary()
		m := app.msgs()
		switch sum.Mode {
		case client.HostSwitcherModeEmpty:
			if sum.ActiveConnecting {
				if sum.SyncPercentKnown {
					return m.SidebarHostConnecting() + fmt.Sprintf(" · %d%%", sum.SyncPercent)
				}
				return m.SidebarHostConnecting()
			}
			return "skein"
		case client.HostSwitcherModeSingleHost, client.HostSwitcherModeScopedHost:
			name := app.localizedHostSwitcherName(sum.SelectedHostName, sum.SelectedHostID, sum.SelectedIsLocal)
			if name == "" {
				name = "skein"
			}
			if sum.ActiveConnecting && sum.SyncPercentKnown {
				return name + fmt.Sprintf(" · %d%%", sum.SyncPercent)
			}
			return name
		case client.HostSwitcherModeAllHosts:
			if sum.ActiveConnecting && sum.SyncPercentKnown {
				connectingName := app.localizedHostSwitcherName(sum.ConnectingName, sum.ConnectingHostID, sum.ConnectingIsLocal)
				if connectingName == "" {
					connectingName = m.SidebarHostConnecting()
				}
				return connectingName + fmt.Sprintf(" · %d%%", sum.SyncPercent)
			}
			return m.SidebarHostScopeAll()
		default:
			return "skein"
		}
	}

	accessibleLabel := func() string {
		app.sidebarRev.Get()
		app.shellRev.Get()
		entries, sum := computeSummary()
		m := app.msgs()
		connectingName := app.localizedHostSwitcherName(sum.ConnectingName, sum.ConnectingHostID, sum.ConnectingIsLocal)
		if sum.Mode == client.HostSwitcherModeEmpty {
			if sum.ActiveConnecting {
				if connectingName != "" {
					txt := m.SidebarHostConnectingNamed(connectingName)
					if sum.SyncPercentKnown {
						txt += fmt.Sprintf(" · %d%%", sum.SyncPercent)
					}
					return txt
				}
				return m.SidebarHostConnecting()
			}
			return "skein"
		}
		if sum.ActiveConnecting {
			txt := m.SidebarHostConnecting()
			if connectingName != "" {
				txt = m.SidebarHostConnectingNamed(connectingName)
			}
			if sum.SyncPercentKnown {
				txt += fmt.Sprintf(" · %d%%", sum.SyncPercent)
			}
			return txt
		}
		switch sum.Mode {
		case client.HostSwitcherModeSingleHost, client.HostSwitcherModeScopedHost:
			displayName := app.localizedHostSwitcherName(sum.SelectedHostName, sum.SelectedHostID, sum.SelectedIsLocal)
			if sum.Tone == client.HostSwitcherToneLive {
				return m.SidebarHostOnlineNamed(displayName)
			}
			return m.SidebarHostOfflineNamed(displayName)
		case client.HostSwitcherModeAllHosts:
			if sum.LiveCount > 0 {
				return m.SidebarHostOnlineCount(sum.LiveCount, sum.TotalCount)
			}
			firstHostName := m.SidebarHostLocal()
			if len(entries) > 0 {
				firstHostName = app.localizedHostDisplayName(entries[0])
			}
			return m.SidebarHostOfflineNamed(firstHostName)
		default:
			return "skein"
		}
	}

	trigger := ui.ButtonBase().Key("btn-sidebar-host-switcher").
		Group().
		Role(ui.RoleButton).
		Label(accessibleLabel).
		Tooltip(func() string {
			lbl := accessibleLabel()
			details := app.msgs().SidebarHostToggleDetails()
			if lbl == "" || lbl == "skein" {
				return details
			}
			return lbl + " · " + details
		}).
		KeepFocus().
		TabStop(false).
		Style(
			s.Height(28),
			s.MinWidth(0),
			s.MaxWidth(func() s.Length {
				app.shellRev.Get()
				winW := c.Size().Get().Width
				effSide := app.effectiveSidebarWidth(winW)
				if w := app.sidebarWidthSig.Get(); w > 0 && w < effSide {
					effSide = w
				}
				if effSide <= 0 {
					return s.Px(190)
				}
				tb := computeTitleBarClearance(c.TitleBar().Get())
				shellPad := app.shellOuterInsets(tb)
				headerPadH := Space3
				headerGap := Space2
				if isCompact() {
					headerPadH = Space2
					headerGap = SpaceTight
				}
				padLeft := titleBarEdgePad(headerPadH, tb.Left, shellPad.Left)
				avail := effSide - padLeft - headerPadH - 26 - headerGap*2 - 8
				if avail < 64 {
					avail = 64
				}
				return s.Px(avail)
			}),
			s.Gap(SpaceTight),
			s.Radius(RadiusMD),
			s.Align(s.Center),
			s.Justify(s.Start),
			s.Cursor(s.CursorPointer),
			transitionInteractiveColors().attr(),
			s.Dynamic(func() s.Attr {
				app.themeRev.Get()
				app.shellRev.Get()
				spec := app.currentTheme()
				rowHover, _ := app.effectiveSidebarRowStateBg(spec)
				padH := SpaceTight
				if isCompact() {
					padH = Space1
				}
				if open.Get() {
					return s.Of(s.Padding(0, padH), s.Background(rowHover))
				}
				return s.Of(
					s.Padding(0, padH),
					s.Background(spec.Transparent),
					s.Hover(s.Background(rowHover)),
					s.Pressed(s.Background(rowHover)),
				)
			}),
		)

	chevronStyle := s.Dynamic(func() s.Attr {
		if open.Get() {
			return s.TextColor(s.Palette.Text)
		}
		return s.Of(
			s.TextColor(s.Palette.TextMuted),
			s.GroupHover(s.TextColor(s.Palette.Text)),
		)
	})

	trigger.Children(func() {
		// 1. 6px circular semantic status dot (hidden in empty non-connecting state).
		ui.Show(func() bool {
			app.sidebarRev.Get()
			app.shellRev.Get()
			_, sum := computeSummary()
			return sum.Mode != client.HostSwitcherModeEmpty || sum.ActiveConnecting
		}, func() {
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
					_, sum := computeSummary()
					switch sum.Tone {
					case client.HostSwitcherToneLive:
						return spec.Tokens.StatusDone
					case client.HostSwitcherToneConnecting:
						return spec.Tokens.StatusApproval
					default:
						return s.Palette.TextMuted.Alpha(0.55)
					}
				}),
			)
		})

		// 2. Primary title.
		ui.Text(primaryTitle).Style(
			s.FontSize(13),
			s.FontWeight(600),
			s.SingleLine(true),
			s.MinWidth(0),
			s.TextColor(func() s.Color {
				app.sidebarRev.Get()
				app.shellRev.Get()
				_, sum := computeSummary()
				if sum.Tone == client.HostSwitcherToneOffline && sum.Mode != client.HostSwitcherModeEmpty {
					return s.Palette.TextMuted
				}
				return s.Palette.Text
			}),
			s.GroupHover(s.TextColor(s.Palette.Text)),
		).TruncateMiddle()

		// 3. Optional compact status pill (only when !isCompact() in AllHosts non-connecting state).
		ui.Show(func() bool {
			app.sidebarRev.Get()
			app.shellRev.Get()
			if isCompact() {
				return false
			}
			_, sum := computeSummary()
			return sum.Mode == client.HostSwitcherModeAllHosts && !sum.ActiveConnecting
		}, func() {
			ui.Text(func() string {
				app.sidebarRev.Get()
				app.shellRev.Get()
				_, sum := computeSummary()
				return fmt.Sprintf("%d/%d", sum.LiveCount, sum.TotalCount)
			}).Style(
				s.FontSize(10),
				s.FontFeatures("tnum"),
				s.FontWeight(500),
				s.SingleLine(true),
				s.NoShrink(true),
				s.TextColor(s.Palette.TextMuted),
				s.Radius(RadiusPill),
				s.Padding(1, 5),
				s.Background(func() s.Color {
					app.themeRev.Get()
					return app.currentTheme().Tokens.TrayBg
				}),
			)
		})

		// 4. Trailing chevron.
		ui.Text(func() string {
			if open.Get() {
				return "▴"
			}
			return "▾"
		}).Style(
			s.FontSize(10),
			s.SingleLine(true),
			s.NoShrink(true),
			chevronStyle,
		)
	})

	trigger.OnClick(func() {
		app.toggleSidebarHostMenu()
	})

	ui.PopoverBase(trigger, open, func(panel ui.Element) {
		panel.Key("sidebar-host-popover").
			Role(ui.RoleMenu).
			Label(func() string {
				app.shellRev.Get()
				return app.msgs().SidebarHostToggleDetails()
			}).
			KeepFocus().
			TabStop(false).
			Style(
				transitionPopover().attr(),
				s.Margin(s.Pad(Space1, 0, 0, 0)),
				s.BorderWidth(1),
				s.Radius(RadiusXL),
				s.Dynamic(func() s.Attr {
					app.themeRev.Get()
					spec := app.currentTheme()
					return s.Of(
						s.Background(spec.Tokens.PopoverBg),
						s.BorderColor(spec.Tokens.HairlineBorder),
						s.Shadow(s.BoxShadow{X: 0, Y: 10, Blur: 28, Spread: 0, Color: spec.Tokens.ModalShadow}),
					)
				}),
			)

		padV, padH := EvenInset(Space2)
		itemRadius := NestedRadius(RadiusXL, Space2)

		ui.Column().Key("sidebar-host-popover-content").
			Style(
				s.Width(func() s.Length {
					popW := float32(276)
					if winW := c.Size().Get().Width; winW > 0 {
						maxW := max(float32(220), winW-2*Space3)
						if popW > maxW {
							popW = maxW
						}
					}
					return s.Px(popW)
				}),
				s.Padding(padV, padH),
				s.Gap(Space1),
			).
			Children(func() {
				// 1. Header row inside popover: section label on left + live ratio on right when multi-host.
				ui.Row().Key("sidebar-host-popover-header").
					Style(
						s.Width(s.Fill),
						s.Align(s.Center),
						s.Gap(Space2),
						s.Padding(SpaceHair, Space2, SpaceHair, Space2),
					).
					Children(func() {
						ui.Text(func() string {
							app.sidebarRev.Get()
							app.shellRev.Get()
							entries := app.sidebarHostScopeEntries()
							if len(entries) >= 2 {
								return app.msgs().SidebarHostScopeLabel()
							}
							return app.msgs().RemoteModalTitle()
						}).Style(
							s.FontSize(10),
							s.FontWeight(600),
							s.SingleLine(true),
							s.MinWidth(0),
							s.TextColor(s.Palette.TextMuted),
						).TruncateMiddle()

						ui.Spacer()

						ui.Show(func() bool {
							app.sidebarRev.Get()
							app.shellRev.Get()
							return len(app.sidebarHostScopeEntries()) >= 2
						}, func() {
							ui.Text(func() string {
								app.sidebarRev.Get()
								app.shellRev.Get()
								_, sum := computeSummary()
								return fmt.Sprintf("%d/%d", sum.LiveCount, sum.TotalCount)
							}).Style(
								s.FontSize(10),
								s.FontFeatures("tnum"),
								s.FontWeight(600),
								s.SingleLine(true),
								s.NoShrink(true),
								s.TextColor(s.Palette.TextMuted),
							)
						})
					})

				// 2. Scrollable host options (MaxHeight 280).
				ui.ScrollView().Key("sidebar-host-details-scroll").
					Style(s.MaxHeight(s.Px(280)), s.Width(s.Fill)).
					Children(func() {
						ui.Column().Key("sidebar-host-details-list").
							Style(s.Width(s.Fill), s.Gap(SpaceHair)).
							Children(func() {
								// Multi-host "All Hosts" row + divider.
								ui.Show(func() bool {
									app.sidebarRev.Get()
									app.shellRev.Get()
									return len(app.sidebarHostScopeEntries()) >= 2
								}, func() {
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
											s.Radius(itemRadius),
											s.Align(s.Center),
											s.Justify(s.Start),
											s.Cursor(s.CursorPointer),
											transitionInteractiveColors().attr(),
											s.Dynamic(func() s.Attr {
												app.themeRev.Get()
												app.shellRev.Get()
												app.sidebarRev.Get()
												spec := app.currentTheme()
												if isAllSelected() {
													return s.Of(
														s.Background(spec.Tokens.MenuSelectedBg),
														s.Hover(s.Background(spec.Tokens.MenuSelectedBg)),
													)
												}
												return s.Of(
													s.Background(spec.Transparent),
													s.Hover(s.Background(s.Palette.SurfaceHover)),
													s.Pressed(s.Background(s.Palette.SurfaceHover)),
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
										app.closeSidebarHostMenu()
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

								// Individual host rows.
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
													s.Radius(itemRadius),
													s.Align(s.Center),
													s.Justify(s.Start),
													transitionInteractiveColors().attr(),
													s.Dynamic(func() s.Attr {
														app.themeRev.Get()
														app.shellRev.Get()
														app.sidebarRev.Get()
														spec := app.currentTheme()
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
																s.Hover(s.Background(s.Palette.SurfaceHover)),
																s.Pressed(s.Background(s.Palette.SurfaceHover)),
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
														if hsPtr != nil && client.IsHostPhaseConnectingOrSyncing(hsPtr.Phase) {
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
													app.closeSidebarHostMenu()
												}
											})

											// Trailing inline Reconnect button when disconnected in live pool mode.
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
															spec := app.currentTheme()
															return s.Of(
																s.Background(spec.Tokens.TrayBg),
																s.BorderColor(spec.Tokens.HairlineBorder),
																s.Hover(s.Background(s.Palette.SurfaceHover)),
																s.Pressed(s.Background(s.Palette.SurfaceHover)),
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

				// 3. Bottom divider + Manage hosts & pairing row.
				ui.Show(func() bool {
					app.sidebarRev.Get()
					app.shellRev.Get()
					return len(app.sidebarHostScopeEntries()) > 0
				}, func() {
					ui.Box().Style(
						s.Width(s.Fill),
						s.Height(1),
						s.Background(func() s.Color {
							app.themeRev.Get()
							return app.currentTheme().Tokens.HairlineBorder
						}),
					)
				})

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
						s.Height(28),
						s.Padding(0, Space2),
						s.Gap(Space2),
						s.Radius(itemRadius),
						s.Align(s.Center),
						s.Justify(s.Start),
						s.Cursor(s.CursorPointer),
						transitionInteractiveColors().attr(),
						s.Dynamic(func() s.Attr {
							app.themeRev.Get()
							spec := app.currentTheme()
							return s.Of(
								s.Background(spec.Transparent),
								s.Hover(s.Background(s.Palette.SurfaceHover)),
								s.Pressed(s.Background(s.Palette.SurfaceHover)),
							)
						}),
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
					app.closeSidebarHostMenu()
					_ = reg.Execute(actionRemoteHostsOpen, nil)
				})
			})
	})
}
