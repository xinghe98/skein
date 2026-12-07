package gui

import (
	"context"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
)

func (app *App) effectiveBaseAccess(th *threadItem) protocol.AccessMode {
	if th != nil && th.AccessMode != "" && th.AccessMode != protocol.AccessPlan {
		return th.AccessMode
	}
	if th != nil && app.baseAccessBySession != nil {
		if prev, ok := app.baseAccessBySession[th.ID]; ok && prev != "" && prev != protocol.AccessPlan {
			return prev
		}
	}
	if th == nil && app.draftAccessMode != "" && app.draftAccessMode != protocol.AccessPlan {
		return app.draftAccessMode
	}
	if app.defaultBaseAccess != "" && app.defaultBaseAccess != protocol.AccessPlan {
		return app.defaultBaseAccess
	}
	return protocol.AccessFullAuto
}

func (app *App) rememberBaseAccess(th *threadItem, mode protocol.AccessMode) {
	if mode == "" || mode == protocol.AccessPlan {
		return
	}
	app.defaultBaseAccess = mode
	if th == nil || th.ID == "" {
		return
	}
	if app.baseAccessBySession == nil {
		app.baseAccessBySession = make(map[string]protocol.AccessMode)
	}
	app.baseAccessBySession[th.ID] = mode
}

func (app *App) openAccessPopover() {
	if app.securityAlert != nil {
		return
	}
	th := app.activeThread()
	if th == nil && app.activeProject() == nil {
		return
	}
	if app.sessionCreateInFlight {
		app.showToast(app.msgs().ComposerStartingSession(string(app.effectiveComposerHarness())), false)
		return
	}
	if app.isActiveHostSyncing() {
		app.showToastError(app.msgs().TooltipSyncingBlocked())
		return
	}
	if ensureBool(&app.accessPopoverOpen).Peek() {
		app.closeAccessPopover()
		return
	}
	app.dismissAllTransientOverlays(true)
	ensureBool(&app.accessPopoverOpen).Set(true)
	app.vim.SetMode(vim.ModeOverlay)
	app.vim.SetContext(vim.CtxOverlay)
	app.notifyOverlay()
	app.notifyComposer()
	app.notifyVim()
}

func (app *App) closeAccessPopover() {
	if !ensureBool(&app.accessPopoverOpen).Peek() {
		return
	}
	ensureBool(&app.accessPopoverOpen).Set(false)
	app.returnFocusFromComposerPopover()
	app.notifyOverlay()
	app.notifyComposer()
	app.notifyVim()
}

func (app *App) isSessionPlanOn(th *threadItem) bool {
	if th != nil {
		return th.AccessMode == protocol.AccessPlan
	}
	return app.effectiveDraftAccessMode() == protocol.AccessPlan
}

func (app *App) applySessionAccessMode(th *threadItem, mode protocol.AccessMode) {
	if mode == "" || app.sessionCreateInFlight {
		return
	}
	if th == nil {
		if app.activeProject() == nil {
			return
		}
		if app.isActiveHostSyncing() {
			app.showToastError(app.msgs().TooltipSyncingBlocked())
			return
		}
		if mode != protocol.AccessPlan {
			app.rememberBaseAccess(nil, mode)
		} else if cur := app.effectiveDraftAccessMode(); cur != "" && cur != protocol.AccessPlan {
			app.rememberBaseAccess(nil, cur)
		}
		app.draftAccessMode = mode
		app.notifyComposer()
		app.notifyOverlay()
		return
	}
	m := app.msgs()
	if app.isActiveHostSyncing() {
		app.showToastError(m.TooltipSyncingBlocked())
		return
	}
	if mode != protocol.AccessPlan {
		app.rememberBaseAccess(th, mode)
	} else if th.AccessMode != "" && th.AccessMode != protocol.AccessPlan {
		app.rememberBaseAccess(th, th.AccessMode)
	}
	if app.pool != nil {
		if !app.hasLivePoolHost(th.HostID) {
			app.showToastError(m.RemoteHostDisconnectedErr())
			return
		}
		hid := app.resolvePoolHostID(th.HostID)
		sid := th.ID
		th.AccessMode = mode
		app.notifyComposer()
		app.notifyOverlay()
		app.notifySidebar()
		app.bgWG.Add(1)
		go func() {
			defer app.bgWG.Done()
			ctx, cancel := context.WithTimeout(app.bgCtx, 5*time.Second)
			defer cancel()
			if err := app.pool.SetSessionAccessMode(ctx, hid, sid, mode); err != nil {
				app.enqueueActionErrorWith(m, err)
			}
			app.poolDirty.Store(true)
			app.invalidateUI()
		}()
		return
	}
	th.AccessMode = mode
	app.notifyComposer()
	app.notifyOverlay()
	app.notifySidebar()
}

func (app *App) setSessionPlanMode(th *threadItem, on bool) {
	if th == nil && app.activeProject() == nil {
		return
	}
	if on {
		app.applySessionAccessMode(th, protocol.AccessPlan)
		return
	}
	app.applySessionAccessMode(th, app.effectiveBaseAccess(th))
}

func accessIconAndTitle(m interface {
	ComposerAccessSupervised() string
	ComposerAccessEdits() string
	ComposerAccessFull() string
}, mode protocol.AccessMode) (icon *ui.SVG, title string) {
	switch mode {
	case protocol.AccessAsk:
		return iconShieldCheck, m.ComposerAccessSupervised()
	case protocol.AccessAutoEdit:
		return iconPencilLine, m.ComposerAccessEdits()
	default:
		return iconShieldOff, m.ComposerAccessFull()
	}
}

func (app *App) renderAccessChipAndPopover(_ ThemeSpec, _ *threadItem, compact bool) {
	c := ui.Current()
	open := ensureBool(&app.accessPopoverOpen)

	ui.Show(func() bool {
		app.composerRev.Get()
		app.sidebarRev.Get()
		app.shellRev.Get()
		return app.activeThread() != nil || app.activeProject() != nil
	}, func() {
		type accessChipSnap struct {
			baseMode protocol.AccessMode
			planOn   bool
			disabled bool
			glyph    *ui.SVG
			title    string
			label    string
			tip      string
		}

		readChip := func() accessChipSnap {
			app.composerRev.Get()
			app.overlayRev.Get()
			app.sidebarRev.Get()
			app.shellRev.Get()
			app.themeRev.Get()
			curTh := app.activeThread()
			m := app.msgs()
			syncing := app.isActiveHostSyncing()
			starting := app.sessionCreateInFlight
			disabled := syncing || starting
			baseMode := app.effectiveBaseAccess(curTh)
			planOn := app.isSessionPlanOn(curTh)
			glyph, title := accessIconAndTitle(m, baseMode)
			label := title
			if planOn {
				label = title + " · " + m.ComposerPlanShort()
			}
			tip := m.ComposerAccessLabel() + ": " + label
			if syncing {
				tip = m.TooltipSyncingBlocked()
			} else if starting {
				tip = m.ComposerStartingSession(string(app.effectiveComposerHarness()))
			}
			return accessChipSnap{
				baseMode: baseMode,
				planOn:   planOn,
				disabled: disabled,
				glyph:    glyph,
				title:    title,
				label:    label,
				tip:      tip,
			}
		}

		isCompact := func() bool {
			app.shellRev.Get()
			if app.sidebarWidthSig != nil {
				app.sidebarWidthSig.Get()
			}
			if app.rightPanelWidthSig != nil {
				app.rightPanelWidthSig.Get()
			}
			winW := c.Size().Get().Width
			if winW > 0 {
				centerW := app.estimatedCenterWidth(winW)
				return winW < 1080 || (centerW > 0 && centerW < 560)
			}
			return compact
		}

		isDisabled := func() bool { return readChip().disabled }

		trigger := ui.ButtonBase().Key("composer-access-chip").
			Group().
			Role(ui.RoleButton).
			Label(func() string { return readChip().label }).
			Tooltip(func() string { return readChip().tip }).
			KeepFocus().
			Disabled(isDisabled).
			Style(
				s.Height(26),
				s.Padding(func() s.Edges {
					if isCompact() {
						return s.Pad(0, SpaceTight)
					}
					return s.Pad(0, Space2)
				}),
				s.Gap(Space1),
				s.Radius(RadiusLG),
				s.Align(s.Center),
				transitionInteractiveColors().attr(),
				s.When(func() bool { return !isDisabled() },
					s.Cursor(s.CursorPointer),
					s.Hover(s.Background(s.Palette.SurfaceHover)),
					s.Pressed(s.Background(s.Palette.SurfaceHover)),
				),
				s.When(open, s.Background(s.Palette.SurfaceHover)),
			)

		trigger.Children(func() {
			ui.Icon(func() *ui.SVG { return readChip().glyph }).
				Style(
					s.Width(14),
					s.Height(14),
					s.NoShrink(true),
					s.TextColor(func() s.Color {
						st := readChip()
						if !st.disabled {
							if st.planOn {
								return s.Palette.Accent
							}
							if open.Get() {
								return s.Palette.Text
							}
						}
						return s.Palette.TextMuted
					}),
					s.When(func() bool {
						st := readChip()
						return !st.disabled && !st.planOn
					}, s.GroupHover(s.TextColor(s.Palette.Text))),
				)
			ui.Text(func() string { return readChip().title }).
				Style(
					s.FontSize(12),
					s.SingleLine(true),
					s.TextColor(func() s.Color {
						st := readChip()
						if !st.disabled && open.Get() {
							return s.Palette.Text
						}
						return s.Palette.TextMuted
					}),
					s.When(func() bool { return !isDisabled() }, s.GroupHover(s.TextColor(s.Palette.Text))),
				)
			ui.Show(func() bool { return readChip().planOn }, func() {
				ui.Text(func() string {
					app.composerRev.Get()
					app.overlayRev.Get()
					app.shellRev.Get()
					app.themeRev.Get()
					return app.msgs().ComposerPlanShort()
				}).Style(
					s.FontSize(11),
					s.FontWeight(600),
					s.SingleLine(true),
					s.NoShrink(true),
					s.TextColor(s.Palette.Accent),
					s.Background(s.Palette.Accent.Alpha(0.14)),
					s.Padding(1, SpaceTight),
					s.Radius(RadiusPill),
				)
			})
			ui.Text("▾").Style(s.FontSize(10), s.SingleLine(true), s.NoShrink(true), s.TextColor(s.Palette.TextMuted))
		})

		trigger.OnClick(func() {
			if !app.isActiveHostSyncing() && !app.sessionCreateInFlight {
				app.openAccessPopover()
			}
		})

		ui.PopoverBase(trigger, open, func(panel ui.Element) {
			panel.Key("composer-access-popover").
				Label(func() string {
					app.overlayRev.Get()
					app.shellRev.Get()
					app.themeRev.Get()
					return app.msgs().ComposerAccessLabel()
				}).
				Style(
					transitionPopover().attr(),
					s.Radius(RadiusXL),
					s.BorderWidth(1),
					s.Dynamic(func() s.Attr {
						app.themeRev.Get()
						curSpec := app.currentTheme()
						return s.Of(
							s.Background(curSpec.Tokens.PopoverBg),
							s.BorderColor(curSpec.Tokens.HairlineBorder),
							s.Shadow(s.BoxShadow{X: 0, Y: 10, Blur: 28, Spread: 0, Color: curSpec.Tokens.ModalShadow}),
						)
					}),
				)

			padV, padH := EvenInset(Space2)
			itemRadius := NestedRadius(RadiusXL, Space2)
			options := []struct {
				key   string
				mode  protocol.AccessMode
				glyph *ui.SVG
				title func() string
				hint  func() string
			}{
				{
					key:   "access-opt-supervised",
					mode:  protocol.AccessAsk,
					glyph: iconShieldCheck,
					title: func() string {
						app.overlayRev.Get()
						app.shellRev.Get()
						app.themeRev.Get()
						return app.msgs().ComposerAccessSupervised()
					},
					hint: func() string {
						app.overlayRev.Get()
						app.shellRev.Get()
						app.themeRev.Get()
						return app.msgs().ComposerAccessSupervisedHint()
					},
				},
				{
					key:   "access-opt-edits",
					mode:  protocol.AccessAutoEdit,
					glyph: iconPencilLine,
					title: func() string {
						app.overlayRev.Get()
						app.shellRev.Get()
						app.themeRev.Get()
						return app.msgs().ComposerAccessEdits()
					},
					hint: func() string {
						app.overlayRev.Get()
						app.shellRev.Get()
						app.themeRev.Get()
						return app.msgs().ComposerAccessEditsHint()
					},
				},
				{
					key:   "access-opt-full",
					mode:  protocol.AccessFullAuto,
					glyph: iconShieldOff,
					title: func() string {
						app.overlayRev.Get()
						app.shellRev.Get()
						app.themeRev.Get()
						return app.msgs().ComposerAccessFull()
					},
					hint: func() string {
						app.overlayRev.Get()
						app.shellRev.Get()
						app.themeRev.Get()
						return app.msgs().ComposerAccessFullHint()
					},
				},
			}

			planSig := ui.NewSignal(app.isSessionPlanOn(app.activeThread()))
			ui.Watch(func() bool {
				app.composerRev.Get()
				app.overlayRev.Get()
				app.sidebarRev.Get()
				app.shellRev.Get()
				return app.isSessionPlanOn(app.activeThread())
			}, func(on, _ bool) {
				if planSig.Peek() != on {
					planSig.Set(on)
				}
			})

			ui.Column().Key("composer-access-menu").
				Style(
					s.Width(func() s.Length { return s.Px(clampedPopoverWidth(300)) }),
					s.Padding(padV, padH),
					s.Gap(SpaceHair),
				).
				Children(func() {
					for _, opt := range options {
						opt := opt
						isSelected := func() bool {
							app.composerRev.Get()
							app.overlayRev.Get()
							app.sidebarRev.Get()
							app.shellRev.Get()
							return app.effectiveBaseAccess(app.activeThread()) == opt.mode
						}
						row := ui.Row().Key(opt.key).
							Role(ui.RoleOption).
							Label(opt.title).
							Checked(isSelected).
							Focusable().
							Style(
								s.Width(s.Fill),
								s.Padding(SpaceTight, Space2),
								s.Gap(Space2),
								s.Radius(itemRadius),
								s.Align(s.Start),
								s.Cursor(s.CursorPointer),
								transitionInteractiveColors().attr(),
								s.Dynamic(func() s.Attr {
									app.themeRev.Get()
									curSpec := app.currentTheme()
									if isSelected() {
										return s.Background(curSpec.Tokens.MenuSelectedBg)
									}
									return s.Of(
										s.Background(curSpec.Transparent),
										s.Hover(s.Background(s.Palette.SurfaceHover)),
										s.Pressed(s.Background(s.Palette.SurfaceHover)),
									)
								}),
							)

						row.OnClick(func() {
							app.applySessionAccessMode(app.activeThread(), opt.mode)
							app.closeAccessPopover()
						})
						row.Children(func() {
							ui.Box().Style(s.Width(16), s.Height(18), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
								ui.Icon(opt.glyph).Style(
									s.Width(15),
									s.Height(15),
									s.TextColor(func() s.Color {
										if isSelected() {
											return s.Palette.Accent
										}
										return s.Palette.TextMuted
									}),
								)
							})
							ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(SpaceHair)).Children(func() {
								ui.Text(opt.title).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(s.Palette.Text))
								ui.Text(opt.hint).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
							})
							ui.Show(isSelected, func() {
								ui.Box().Style(s.Width(16), s.Height(18), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
									ui.Text("✓").Style(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(s.Palette.Accent))
								})
							})
						})
					}

					ui.Box().Style(
						s.Width(s.Fill),
						s.Height(1),
						s.Margin(Space1, 0),
						s.Background(func() s.Color {
							app.themeRev.Get()
							return app.currentTheme().Tokens.HairlineBorder
						}),
					)

					// Zeron-style orthogonal Plan mode switch row (stays open on toggle).
					planRow := ui.Row().Key("access-opt-plan").
						Style(
							s.Width(s.Fill),
							s.Padding(SpaceTight, Space2),
							s.Gap(Space2),
							s.Radius(itemRadius),
							s.Align(s.Center),
							s.Cursor(s.CursorPointer),
							transitionInteractiveColors().attr(),
							s.Hover(s.Background(s.Palette.SurfaceHover)),
							s.Pressed(s.Background(s.Palette.SurfaceHover)),
						)

					planRow.Children(func() {
						ui.Box().Style(s.Width(16), s.Height(16), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
							ui.Icon(iconListChecks).Style(
								s.Width(15),
								s.Height(15),
								s.TextColor(func() s.Color {
									if planSig.Get() {
										return s.Palette.Accent
									}
									return s.Palette.TextMuted
								}),
							)
						})
						ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(SpaceHair)).Children(func() {
							ui.Text(func() string {
								app.overlayRev.Get()
								app.shellRev.Get()
								app.themeRev.Get()
								return app.msgs().ComposerPlanMode()
							}).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(s.Palette.Text))
							ui.Text(func() string {
								app.overlayRev.Get()
								app.shellRev.Get()
								app.themeRev.Get()
								return app.msgs().ComposerPlanModeHint()
							}).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
						})
						ui.Switch(planSig, "").Key("switch-plan-mode").
							Label(func() string {
								app.overlayRev.Get()
								app.shellRev.Get()
								app.themeRev.Get()
								return app.msgs().ComposerPlanMode()
							}).
							KeepFocus().
							OnChange(func() { app.setSessionPlanMode(app.activeThread(), planSig.Peek()) })
					})
					planRow.OnClick(func() {
						next := !planSig.Peek()
						planSig.Set(next)
						app.setSessionPlanMode(app.activeThread(), next)
					})
				})
		}, ui.Placement{Side: ui.SideTop, Align: s.Start, Offset: SpaceTight, EdgeMargin: Space2})

		onSignalFall(open, func() {
			if !app.isComposerInputBlocked() && (app.vim.Mode() == vim.ModeOverlay || app.vim.Context() == vim.CtxOverlay) {
				app.returnFocusFromComposerPopover()
			}
			app.notifyOverlay()
			app.notifyComposer()
			app.notifyVim()
		})
	})
}
