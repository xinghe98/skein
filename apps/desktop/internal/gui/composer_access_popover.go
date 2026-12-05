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
	if app.defaultBaseAccess != "" && app.defaultBaseAccess != protocol.AccessPlan {
		return app.defaultBaseAccess
	}
	return protocol.AccessAsk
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
	if th == nil {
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
	app.returnToNormalFocus(vim.CtxChat)
}

func (app *App) applySessionAccessMode(th *threadItem, mode protocol.AccessMode) {
	if th == nil || mode == "" {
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
	if th == nil {
		return
	}
	if on {
		app.applySessionAccessMode(th, protocol.AccessPlan)
		return
	}
	app.applySessionAccessMode(th, app.effectiveBaseAccess(th))
}

func accessGlyphAndTitle(m interface {
	ComposerAccessSupervised() string
	ComposerAccessEdits() string
	ComposerAccessFull() string
}, mode protocol.AccessMode) (glyph, title string) {
	switch mode {
	case protocol.AccessAutoEdit:
		return "✎", m.ComposerAccessEdits()
	case protocol.AccessFullAuto:
		return "✦", m.ComposerAccessFull()
	default:
		return "◎", m.ComposerAccessSupervised()
	}
}

func (app *App) renderAccessChipAndPopover(c *ui.Context, spec ThemeSpec, th *threadItem, compact bool) {
	if th == nil {
		return
	}
	t := c.Theme()
	m := app.msgs()
	syncing := app.isActiveHostSyncing()
	baseMode := app.effectiveBaseAccess(th)
	planOn := th.AccessMode == protocol.AccessPlan
	glyph, title := accessGlyphAndTitle(m, baseMode)

	chipLabel := title
	if planOn {
		chipLabel = title + " · " + m.ComposerPlanShort()
	}
	chipTip := m.ComposerAccessLabel() + ": " + chipLabel
	if syncing {
		chipTip = m.TooltipSyncingBlocked()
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
		Disabled(syncing).
		Height(26).
		Padding(0, padH).
		Gap(Space1).
		Radius(RadiusLG).
		AlignItems(ui.Center)
	if !syncing {
		trigger.Cursor(ui.CursorPointer)
	}
	if app.accessPopoverOpen || (trigger.Hovered() && !syncing) {
		trigger.Background(t.SurfaceHover)
	}

	iconCol := t.TextMuted
	textCol := t.TextMuted
	if !syncing {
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
		ui.Text(c, glyph).FontSize(12).SingleLine().Shrink(0).TextColor(iconCol)
		ui.Text(c, title).FontSize(12).SingleLine().TextColor(textCol)
		if planOn {
			ui.Text(c, m.ComposerPlanShort()).
				FontSize(11).
				Bold().
				SingleLine().
				Shrink(0).
				TextColor(t.Accent).
				Background(t.Accent.Alpha(0.14)).
				Padding(1, SpaceTight).
				Radius(RadiusPill)
		}
		ui.Text(c, "▾").FontSize(10).SingleLine().Shrink(0).TextColor(t.TextMuted)
	})

	if trigger.Clicked() && !syncing {
		app.openAccessPopover()
	}

	if !app.accessPopoverOpen {
		return
	}

	pop := ui.PopoverBase(c, trigger, &app.accessPopoverOpen, func(panel ui.Element) {
		panel.Key("composer-access-popover").
			AttachTo(trigger, ui.AnchorTopStart, ui.AnchorBottomStart).
			Margin(0, 0, SpaceTight, 0).
			AttachEdgeMargin(Space2).
			Background(spec.Tokens.PopoverBg).
			Border(1, spec.Tokens.HairlineBorder).
			Radius(RadiusXL).
			Shadow(0, 10, 28, 0, spec.Tokens.ModalShadow)

		itemRadius := NestedRadius(RadiusXL, Space1)
		options := []struct {
			key   string
			mode  protocol.AccessMode
			glyph string
			title string
			hint  string
		}{
			{
				key:   "access-opt-supervised",
				mode:  protocol.AccessAsk,
				glyph: "◎",
				title: m.ComposerAccessSupervised(),
				hint:  m.ComposerAccessSupervisedHint(),
			},
			{
				key:   "access-opt-edits",
				mode:  protocol.AccessAutoEdit,
				glyph: "✎",
				title: m.ComposerAccessEdits(),
				hint:  m.ComposerAccessEditsHint(),
			},
			{
				key:   "access-opt-full",
				mode:  protocol.AccessFullAuto,
				glyph: "✦",
				title: m.ComposerAccessFull(),
				hint:  m.ComposerAccessFullHint(),
			},
		}

		ui.Column(c.Key("composer-access-menu")).
			Width(300).
			MaxWidthPercent(92).
			Padding(Space1).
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
						Cursor(ui.CursorPointer)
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
						ui.Text(c, opt.glyph).FontSize(13).SingleLine().Shrink(0).Padding(1, 0, 0, 0).TextColor(gCol)
						ui.Column(c).Grow(1).MinWidth(0).Gap(SpaceHair).Children(func() {
							ui.Text(c, opt.title).FontSize(13).Bold().TextColor(t.Text)
							ui.Text(c, opt.hint).FontSize(11).TextColor(t.TextMuted)
						})
						if selected {
							ui.Text(c, "✓").FontSize(12).Bold().Shrink(0).Padding(1, 0, 0, 0).TextColor(t.Accent)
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
					Cursor(ui.CursorPointer)
				if planRow.Hovered() {
					planRow.Background(t.SurfaceHover)
				}
				var switchChanged bool
				planRow.Children(func() {
					gCol := t.TextMuted
					if planOn {
						gCol = t.Accent
					}
					ui.Text(c, "▤").FontSize(13).SingleLine().Shrink(0).TextColor(gCol)
					ui.Column(c).Grow(1).MinWidth(0).Gap(SpaceHair).Children(func() {
						ui.Text(c, m.ComposerPlanMode()).FontSize(13).Bold().TextColor(t.Text)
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

	if pop.Dismissed() {
		app.returnToNormalFocus(vim.CtxChat)
	}
}
