package gui

import (
	"context"
	"time"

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
	if app.accessPopoverOpen {
		app.closeAccessPopover()
		return
	}
	app.dismissAllTransientOverlays(true)
	app.accessPopoverOpen = true
	app.vim.SetMode(vim.ModeOverlay)
	app.vim.SetContext(vim.CtxOverlay)
}

func (app *App) closeAccessPopover() {
	if !app.accessPopoverOpen {
		return
	}
	app.accessPopoverOpen = false
	app.returnFocusFromComposerPopover()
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

func (app *App) renderAccessChipAndPopover(c *ui.Context, spec ThemeSpec, th *threadItem, compact bool) {
	if th == nil && app.activeProject() == nil {
		return
	}
	t := c.Theme()
	m := app.msgs()
	syncing := app.isActiveHostSyncing()
	starting := app.sessionCreateInFlight
	disabled := syncing || starting
	baseMode := app.effectiveBaseAccess(th)
	curAccess := app.effectiveDraftAccessMode()
	if th != nil {
		curAccess = th.AccessMode
	}
	planOn := curAccess == protocol.AccessPlan
	glyph, title := accessIconAndTitle(m, baseMode)

	chipLabel := title
	if planOn {
		chipLabel = title + " · " + m.ComposerPlanShort()
	}
	chipTip := m.ComposerAccessLabel() + ": " + chipLabel
	if syncing {
		chipTip = m.TooltipSyncingBlocked()
	} else if starting {
		chipTip = m.ComposerStartingSession(string(app.effectiveComposerHarness()))
	}

	padH := Space2
	if compact {
		padH = SpaceTight
	}

	trigger := ui.ButtonBase(c.Key("composer-access-chip")).
		Role(ui.RoleButton).
		Label(chipLabel).
		Tooltip(chipTip).
		KeepFocus().
		Disabled(disabled).
		Height(26).
		Padding(0, padH).
		Gap(Space1).
		Radius(RadiusLG).
		AlignItems(ui.Center).
		Transition(transitionInteractiveColors())
	if !disabled {
		trigger.Cursor(ui.CursorPointer)
	}
	if app.accessPopoverOpen || (trigger.Hovered() && !disabled) {
		trigger.Background(t.SurfaceHover)
	}

	iconCol := t.TextMuted
	textCol := t.TextMuted
	if !disabled {
		if planOn {
			iconCol = t.Accent
		}
		if app.accessPopoverOpen || trigger.Hovered() {
			textCol = t.Text
			if !planOn {
				iconCol = t.Text
			}
		}
	}

	trigger.Children(func() {
		ui.Icon(c, glyph).Size(14, 14).Shrink(0).TextColor(iconCol)
		ui.Text(c, title).FontSize(12).SingleLine().TextColor(textCol)
		if planOn {
			ui.Text(c, m.ComposerPlanShort()).
				FontSize(11).
				FontWeight(600).
				SingleLine().
				Shrink(0).
				TextColor(t.Accent).
				Background(t.Accent.Alpha(0.14)).
				Padding(1, SpaceTight).
				Radius(RadiusPill)
		}
		ui.Text(c, "▾").FontSize(10).SingleLine().Shrink(0).TextColor(t.TextMuted)
	})

	if trigger.Clicked() && !disabled {
		app.openAccessPopover()
	}

	if !app.accessPopoverOpen {
		return
	}

	pop := ui.PopoverBase(c, trigger, &app.accessPopoverOpen, func(panel ui.Element) {
		panel.Key("composer-access-popover").
			Label(m.ComposerAccessLabel()).
			AttachTo(trigger, ui.AnchorTopStart, ui.AnchorBottomStart).
			Margin(0, 0, SpaceTight, 0).
			AttachEdgeMargin(Space2).
			Background(spec.Tokens.PopoverBg).
			Border(1, spec.Tokens.HairlineBorder).
			Radius(RadiusXL).
			Shadow(0, 10, 28, 0, spec.Tokens.ModalShadow)

		popW := clampedPopoverWidth(c, 300)
		padV, padH := EvenInset(Space2)
		itemRadius := NestedRadius(RadiusXL, Space2)
		options := []struct {
			key   string
			mode  protocol.AccessMode
			glyph *ui.SVG
			title string
			hint  string
		}{
			{
				key:   "access-opt-supervised",
				mode:  protocol.AccessAsk,
				glyph: iconShieldCheck,
				title: m.ComposerAccessSupervised(),
				hint:  m.ComposerAccessSupervisedHint(),
			},
			{
				key:   "access-opt-edits",
				mode:  protocol.AccessAutoEdit,
				glyph: iconPencilLine,
				title: m.ComposerAccessEdits(),
				hint:  m.ComposerAccessEditsHint(),
			},
			{
				key:   "access-opt-full",
				mode:  protocol.AccessFullAuto,
				glyph: iconShieldOff,
				title: m.ComposerAccessFull(),
				hint:  m.ComposerAccessFullHint(),
			},
		}

		ui.Column(c.Key("composer-access-menu")).
			Width(popW).
			Padding(padV, padH).
			Gap(SpaceHair).
			Children(func() {
				for _, opt := range options {
					opt := opt
					selected := baseMode == opt.mode
					row := ui.Row(c.Key(opt.key)).
						Role(ui.RoleOption).
						Label(opt.title).
						Checked(selected).
						Focusable().
						FillWidth().
						Padding(SpaceTight, Space2).
						Gap(Space2).
						Radius(itemRadius).
						AlignItems(ui.Start).
						Cursor(ui.CursorPointer).
						Transition(transitionInteractiveColors())
					if selected {
						row.Background(spec.Tokens.MenuSelectedBg)
					} else if row.Hovered() {
						row.Background(t.SurfaceHover)
					}
					if row.Clicked() {
						app.applySessionAccessMode(th, opt.mode)
						app.closeAccessPopover()
					}
					row.Children(func() {
						gCol := t.TextMuted
						if selected {
							gCol = t.Accent
						}
						ui.Box(c).Size(16, 18).Shrink(0).Center().Children(func() {
							ui.Icon(c, opt.glyph).Size(15, 15).TextColor(gCol)
						})
						ui.Column(c).Grow(1).MinWidth(0).Gap(SpaceHair).Children(func() {
							ui.Text(c, opt.title).FontSize(12).FontWeight(600).TextColor(t.Text)
							ui.Text(c, opt.hint).FontSize(11).TextColor(t.TextMuted)
						})
						if selected {
							ui.Box(c).Size(16, 18).Shrink(0).Center().Children(func() {
								ui.Text(c, "✓").FontSize(12).Bold().TextColor(t.Accent)
							})
						}
					})
				}

				ui.Box(c).FillWidth().Height(1).Margin(Space1, 0).Background(spec.Tokens.HairlineBorder)

				// Zeron-style orthogonal Plan mode switch row (stays open on toggle).
				planVal := planOn
				planRow := ui.Row(c.Key("access-opt-plan")).
					FillWidth().
					Padding(SpaceTight, Space2).
					Gap(Space2).
					Radius(itemRadius).
					AlignItems(ui.Center).
					Cursor(ui.CursorPointer).
					Transition(transitionInteractiveColors())
				if planRow.Hovered() {
					planRow.Background(t.SurfaceHover)
				}
				var switchChanged bool
				planRow.Children(func() {
					gCol := t.TextMuted
					if planOn {
						gCol = t.Accent
					}
					ui.Box(c).Size(16, 16).Shrink(0).Center().Children(func() {
						ui.Icon(c, iconListChecks).Size(15, 15).TextColor(gCol)
					})
					ui.Column(c).Grow(1).MinWidth(0).Gap(SpaceHair).Children(func() {
						ui.Text(c, m.ComposerPlanMode()).FontSize(12).FontWeight(600).TextColor(t.Text)
						ui.Text(c, m.ComposerPlanModeHint()).FontSize(11).TextColor(t.TextMuted)
					})
					sw := ui.Switch(c.Key("switch-plan-mode"), &planVal).
						Label(m.ComposerPlanMode()).
						KeepFocus()
					switchChanged = sw.Changed()
				})
				if switchChanged {
					app.setSessionPlanMode(th, planVal)
				} else if planRow.Clicked() {
					app.setSessionPlanMode(th, !planOn)
				}
			})
	})

	if pop.Valid() {
		pop.Transition(transitionPopover())
	}
	if pop.Dismissed() {
		app.returnFocusFromComposerPopover()
	}
}
