package gui

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/apps/desktop/locales"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/pkg/protocol"
)

type pendingUsageOutcome struct {
	seq     uint64
	summary *protocol.UsageSummaryResult
	errText string
	silent  bool
}

func (app *App) isUsagePageVisible() bool {
	return app != nil && app.settingsOpen && app.settingsPage == settingsPageUsage && app.securityAlert == nil
}

func (app *App) effectiveUsageRefreshInterval() time.Duration {
	if app != nil && app.usageRefreshInterval > 0 {
		return app.usageRefreshInterval
	}
	return client.UsageAutoRefreshInterval
}

func (app *App) effectiveUsageRange() protocol.UsageRange {
	if app == nil || !app.usageRange.Valid() {
		return protocol.UsageRange30D
	}
	return app.usageRange
}

func (app *App) effectiveUsageChartMetric() string {
	if app != nil && app.usageChartMetric == "cost" {
		return "cost"
	}
	return "tokens"
}

func (app *App) setUsageRange(rng protocol.UsageRange) {
	if !rng.Valid() {
		rng = protocol.UsageRange30D
	}
	if app.usageRange == rng && app.usageSummary != nil && !app.usageLoading {
		return
	}
	app.usageRange = rng
	app.refreshUsageSummaryAsync()
}

func (app *App) setUsageHarnessFilter(hk protocol.HarnessKind) {
	if app.usageHarnessFilter == hk {
		return
	}
	app.usageHarnessFilter = hk
	app.refreshUsageSummaryAsync()
}

func (app *App) setUsageHostFilter(hostID string) {
	hostID = strings.TrimSpace(hostID)
	if app.usageHostFilter == hostID {
		return
	}
	app.usageHostFilter = hostID
	app.refreshUsageSummaryAsync()
}

// isUsageRefreshLocked scopes reconnect/sync lockout on the Usage page to the
// currently queried host (or all-hosts when no host is live yet), while keeping
// the Usage entry itself and unaffected live hosts interactive.
func (app *App) isUsageRefreshLocked() bool {
	if app == nil || app.pool == nil {
		return false
	}
	if hid := strings.TrimSpace(app.usageHostFilter); hid != "" {
		return app.isHostConnectingOrSyncing(hid)
	}
	return app.isSettingsAddProjectLocked()
}

func (app *App) setUsageChartMetric(metric string) {
	if metric != "cost" {
		metric = "tokens"
	}
	if app.usageChartMetric == metric {
		return
	}
	app.usageChartMetric = metric
	app.notifyUsage()
}

// refreshUsageSummaryAsync reloads local Skein usage statistics for the active
// time range, harness filter, and host filter. In demo/offline mode without a
// connected pool, it synthesizes a deterministic local sample summary.
func (app *App) refreshUsageSummaryAsync() {
	app.refreshUsageSummaryAsyncInternal(false, false)
}

func (app *App) refreshUsageSummaryAsyncWithOptions(refreshPricing bool) {
	app.refreshUsageSummaryAsyncInternal(refreshPricing, false)
}

func (app *App) refreshUsageSummarySilentAsync() {
	app.refreshUsageSummaryAsyncInternal(false, true)
}

func (app *App) refreshUsageSummaryAsyncInternal(refreshPricing bool, silent bool) {
	if app == nil {
		return
	}
	if silent {
		if app.usageLoading || app.usageRefreshInFlight || app.isUsageRefreshLocked() {
			return
		}
		refreshPricing = false
	}
	rng := app.effectiveUsageRange()
	app.usageRange = rng
	if app.usageChartMetric != "cost" {
		app.usageChartMetric = "tokens"
	}

	now := app.clockNow()
	if now.IsZero() {
		now = time.Now()
	}
	_, offSec := time.Now().Zone()
	tzOffsetMin := offSec / 60

	if app.pool == nil {
		app.usageReqSeq++
		sample := buildSampleUsageSummary(rng, app.usageHarnessFilter, now, tzOffsetMin)
		app.usageSummary = &sample
		app.usageLoading = false
		app.usageRefreshInFlight = false
		app.usageErr = ""
		app.usageLastRefreshedAt = now
		app.notifyUsage()
		if !silent && app.isUsagePageVisible() {
			app.restartUsageAutoRefreshTicker()
		}
		return
	}

	app.usageReqSeq++
	reqSeq := app.usageReqSeq
	harness := app.usageHarnessFilter
	hostID := strings.TrimSpace(app.usageHostFilter)
	msgs := app.msgs()

	app.usageRefreshInFlight = true
	if !silent || app.usageSummary == nil {
		app.usageLoading = true
		app.usageErr = ""
		app.notifyUsage()
	}
	if !silent && app.isUsagePageVisible() {
		app.restartUsageAutoRefreshTicker()
	}

	app.bgWG.Add(1)
	go func(seq uint64, r protocol.UsageRange, h protocol.HarnessKind, hid string, tzMin int, forcePricing bool, isSilent bool, m locales.Messages) {
		defer app.bgWG.Done()
		ctx, cancel := context.WithTimeout(app.bgCtx, 8*time.Second)
		defer cancel()

		params := protocol.UsageSummaryParams{
			Range:                 r,
			Harness:               h,
			TimezoneOffsetMinutes: tzMin,
			RefreshPricing:        forcePricing,
		}
		var (
			res protocol.UsageSummaryResult
			err error
		)
		if hid != "" {
			res, err = app.pool.GetUsageSummary(ctx, hid, params)
		} else {
			res, err = app.pool.GetAllHostsUsageSummary(ctx, params)
		}

		outcome := &pendingUsageOutcome{seq: seq, silent: isSilent}
		if err != nil {
			if ctx.Err() != nil && app.bgCtx.Err() != nil {
				return
			}
			outcome.errText = localizeRPCErrorWith(m, err)
		} else {
			cp := res
			outcome.summary = &cp
		}

		app.storePendingUsageOutcome(outcome)
		app.postUI(app.drainPendingUsageResult)
	}(reqSeq, rng, harness, hostID, tzOffsetMin, refreshPricing, silent, msgs)
}

func (app *App) storePendingUsageOutcome(outcome *pendingUsageOutcome) {
	if app == nil || outcome == nil {
		return
	}
	app.usageMu.Lock()
	if app.pendingUsage == nil || outcome.seq >= app.pendingUsage.seq {
		app.pendingUsage = outcome
	}
	app.usageMu.Unlock()
}

func (app *App) drainPendingUsageResult() {
	if app == nil {
		return
	}
	app.usageMu.Lock()
	out := app.pendingUsage
	app.pendingUsage = nil
	app.usageMu.Unlock()
	if out == nil {
		return
	}
	if out.seq != app.usageReqSeq {
		return
	}
	app.usageRefreshInFlight = false
	app.usageLoading = false
	if out.errText != "" {
		if !out.silent || app.usageSummary == nil {
			app.usageErr = out.errText
		}
	} else {
		app.usageErr = ""
		app.usageSummary = out.summary
		now := app.clockNow()
		if now.IsZero() {
			now = time.Now()
		}
		app.usageLastRefreshedAt = now
	}
	app.notifyUsage()
}

func (app *App) startUsageAutoRefreshTicker() {
	if app == nil || !app.isUsagePageVisible() {
		return
	}
	if app.headless && app.usageRefreshInterval <= 0 {
		return
	}
	if app.bgCtx == nil {
		return
	}
	app.usageTickMu.Lock()
	if app.usageTickCancel != nil {
		app.usageTickMu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(app.bgCtx)
	app.usageTickCancel = cancel
	interval := app.effectiveUsageRefreshInterval()
	app.usageTickMu.Unlock()

	app.bgWG.Add(1)
	go func() {
		defer app.bgWG.Done()
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				app.postUI(func() {
					if ctx.Err() != nil {
						return
					}
					if !app.isUsagePageVisible() {
						app.stopUsageAutoRefreshTicker()
						return
					}
					app.refreshUsageSummarySilentAsync()
				})
			}
		}
	}()
}

func (app *App) stopUsageAutoRefreshTicker() {
	if app == nil {
		return
	}
	app.usageTickMu.Lock()
	cancel := app.usageTickCancel
	app.usageTickCancel = nil
	app.usageTickMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (app *App) restartUsageAutoRefreshTicker() {
	if app == nil {
		return
	}
	if !app.isUsagePageVisible() {
		app.stopUsageAutoRefreshTicker()
		return
	}
	if app.headless && app.usageRefreshInterval <= 0 {
		return
	}
	app.stopUsageAutoRefreshTicker()
	app.startUsageAutoRefreshTicker()
}

func (app *App) refreshUsageIfStaleOnFocus() {
	if !app.isUsagePageVisible() {
		return
	}
	app.startUsageAutoRefreshTicker()
	now := app.clockNow()
	if now.IsZero() {
		now = time.Now()
	}
	if app.usageLastRefreshedAt.IsZero() || now.Sub(app.usageLastRefreshedAt) >= app.effectiveUsageRefreshInterval() {
		app.refreshUsageSummarySilentAsync()
		app.restartUsageAutoRefreshTicker()
	}
}

// -----------------------------------------------------------------------------
// Page: Usage & Spend Statistics (Local Skein Rollup)
// -----------------------------------------------------------------------------

func (app *App) renderSettingsUsagePage(_ ThemeSpec) {
	m := app.msgs()

	renderSettingsPageHeader(m.SettingsPageUsage(), m.SettingsPageUsageDesc(), func() {
		refreshBtn := ui.ButtonBase().Key("btn-usage-refresh").
			Group().
			Label(m.UsageRefreshBtn()).
			Tooltip(func() string {
				app.usageRev.Get()
				if app.usageLoading {
					return m.UsageLoading()
				}
				return m.UsageRefreshBtn()
			}).
			KeepFocus().
			Disabled(func() bool {
				app.usageRev.Get()
				app.shellRev.Get()
				app.overlayRev.Get()
				return app.usageLoading || app.isUsageRefreshLocked()
			}).
			Style(
				s.NoShrink(true),
				s.Align(s.Center),
				s.Justify(s.Center),
				s.Gap(SpaceTight),
				s.Padding(SpaceTight, Space3),
				s.Radius(RadiusLG),
				s.BorderWidth(1),
				s.Background(s.Palette.Surface),
				s.BorderColor(func() s.Color {
					app.themeRev.Get()
					app.usageRev.Get()
					if app.usageLoading {
						return app.currentTheme().UI.Accent.Alpha(0.45)
					}
					return app.currentTheme().Tokens.HairlineBorder
				}),
				s.Cursor(s.CursorPointer),
				s.When(func() bool {
					app.usageRev.Get()
					app.shellRev.Get()
					app.overlayRev.Get()
					return app.usageLoading || app.isUsageRefreshLocked()
				}, s.Cursor(s.CursorDefault)),
				s.Opacity(func() float32 {
					app.usageRev.Get()
					app.shellRev.Get()
					app.overlayRev.Get()
					if !app.usageLoading && app.isUsageRefreshLocked() {
						return 0.45
					}
					return 1
				}),
				s.Hover(s.Background(s.Palette.SurfaceHover)),
				s.Pressed(s.Background(s.Palette.SurfacePressed)),
				transitionInteractiveColors().attr(),
			)
		refreshBtn.Children(func() {
			c := ui.Current()
			type usageRefreshIconKey struct {
				loading      bool
				animate      bool
				reduceMotion bool
				themeRev     uint64
			}
			ui.DynamicOn(func() usageRefreshIconKey {
				app.usageRev.Get()
				return usageRefreshIconKey{
					loading:      app.usageLoading,
					animate:      app.shouldAnimateThinkingIn(c),
					reduceMotion: c != nil && c.Preferences().ReduceMotion,
					themeRev:     app.themeRev.Get(),
				}
			}, func(k usageRefreshIconKey) {
				if k.loading {
					renderInlineSpinnerBox(
						"usage-refresh-spinner",
						14,
						s.Palette.Accent,
						s.Palette.TextMuted,
						m.UsageLoading(),
						k.animate,
						k.reduceMotion,
					)
					return
				}
				ui.Icon(iconRefreshCw).Style(
					s.Width(14),
					s.Height(14),
					s.NoShrink(true),
					s.TextColor(s.Palette.TextMuted),
					s.GroupHover(s.TextColor(s.Palette.Text)),
				)
			})
			ui.Text(m.UsageRefreshBtn()).Style(
				s.FontSize(12),
				s.FontWeight(600),
				s.TextColor(s.Palette.Text),
			)
		})
		refreshBtn.OnClick(func() {
			if !app.usageLoading && !app.isUsageRefreshLocked() {
				app.refreshUsageSummaryAsyncWithOptions(true)
			}
		})
	})

	// Filter Row: Time range segmented control + Harness filter pills + optional Host filter pills
	ui.Column().Key("usage-filters").Style(s.Width(s.Fill), s.Gap(SpaceSnug)).Children(func() {
		ui.Row().Key("usage-filter-primary-row").
			Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(Space3), s.Wrap(true)).
			Children(func() {
				renderSegmentedControl("usage-range", []segmentedOption{
					{ID: string(protocol.UsageRangeToday), Label: m.UsageRangeToday()},
					{ID: string(protocol.UsageRange7D), Label: m.UsageRange7d()},
					{ID: string(protocol.UsageRange30D), Label: m.UsageRange30d()},
					{ID: string(protocol.UsageRangeAll), Label: m.UsageRangeAll()},
				}, func() string {
					app.usageRev.Get()
					return string(app.effectiveUsageRange())
				}, func(next string) {
					app.setUsageRange(protocol.UsageRange(next))
				})

				// Harness filter pills with brand logos
				ui.Row().Key("usage-harness-filters").
					Role(ui.RoleRadioGroup).
					Style(s.Align(s.Center), s.Gap(SpaceTight), s.Wrap(true)).
					Children(func() {
						harnessOpts := []struct {
							kind  protocol.HarnessKind
							key   string
							label string
						}{
							{kind: "", key: "all", label: m.UsageFilterAllHarnesses()},
							{kind: protocol.HarnessCodex, key: string(protocol.HarnessCodex), label: "Codex"},
							{kind: protocol.HarnessOMP, key: string(protocol.HarnessOMP), label: "OMP"},
							{kind: protocol.HarnessOpenCode, key: string(protocol.HarnessOpenCode), label: "OpenCode"},
							{kind: protocol.HarnessAntigravity, key: string(protocol.HarnessAntigravity), label: "Antigravity"},
							{kind: protocol.HarnessDroid, key: string(protocol.HarnessDroid), label: "Droid"},
						}
						for _, opt := range harnessOpts {
							opt := opt
							isActive := func() bool {
								app.usageRev.Get()
								return app.usageHarnessFilter == opt.kind
							}
							pill := ui.Row().Key("usage-filter-harness-"+opt.key).
								Role(ui.RoleRadio).
								Checked(isActive).
								Label(opt.label).
								Focusable().
								Style(
									s.Align(s.Center),
									s.Gap(Space1),
									s.Padding(Space1, SpaceSnug),
									s.Radius(RadiusPill),
									s.BorderWidth(1),
									s.Cursor(s.CursorPointer),
									s.Background(s.Palette.Surface),
									s.BorderColor(func() s.Color {
										app.themeRev.Get()
										return app.currentTheme().Tokens.HairlineBorder
									}),
									s.Hover(s.Background(s.Palette.SurfaceHover)),
									s.Pressed(s.Background(s.Palette.SurfacePressed)),
									s.Checked(
										s.Background(s.Palette.SurfaceHover),
										s.BorderColor(s.Palette.Accent),
									),
									transitionInteractiveColors().attr(),
								)
							pill.OnClick(func() {
								app.setUsageHarnessFilter(opt.kind)
							})
							pill.Children(func() {
								if opt.kind != "" {
									renderBrandLogo(protocol.ResolveHarnessBrand(opt.kind), 13)
								}
								ui.Text(opt.label).Style(
									s.FontSize(12),
									s.SingleLine(true),
									s.TextColor(s.Palette.TextMuted),
									s.When(isActive, s.TextColor(s.Palette.Text), s.FontWeight(600)),
								)
							})
						}
					})
			})

		// Host filter pills (rendered dynamically only when >1 host is configured)
		ui.Dynamic(func() {
			app.usageRev.Get()
			app.shellRev.Get()
			app.overlayRev.Get()
			app.themeRev.Get()
			if len(app.hosts) <= 1 {
				return
			}
			spec := app.currentTheme()
			ui.Row().Key("usage-host-filters").
				Role(ui.RoleRadioGroup).
				Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(SpaceTight), s.Wrap(true)).
				Children(func() {
					renderHostPill := func(key, hostID, label string, disabled bool) {
						active := app.usageHostFilter == hostID
						bg := s.Palette.Surface
						borderCol := spec.Tokens.HairlineBorder
						textCol := s.Palette.TextMuted
						weight := s.FontWeight(400)
						if active {
							bg = s.Palette.SurfaceHover
							borderCol = s.Palette.Accent
							textCol = s.Palette.Text
							weight = s.FontWeight(600)
						}
						pill := ui.Row().Key("usage-filter-host-"+key).
							Role(ui.RoleRadio).
							Checked(active).
							Disabled(disabled).
							Label(label).
							Focusable().
							Style(
								s.Align(s.Center),
								s.Padding(Space1, SpaceSnug),
								s.Radius(RadiusPill),
								s.BorderWidth(1),
								s.Cursor(s.CursorPointer),
								s.Background(bg),
								s.BorderColor(borderCol),
								s.Hover(s.Background(s.Palette.SurfaceHover)),
								s.When(disabled, s.Opacity(0.45), s.Cursor(s.CursorDefault)),
								transitionInteractiveColors().attr(),
							)
						pill.OnClick(func() {
							if !disabled {
								app.setUsageHostFilter(hostID)
							}
						})
						pill.Children(func() {
							ui.Text(label).Style(s.FontSize(12), s.SingleLine(true), s.TextColor(textCol), weight)
						})
					}

					renderHostPill("all", "", m.UsageFilterAllHosts(), false)
					for _, hs := range app.hosts {
						label := strings.TrimSpace(hs.Host.Name)
						if label == "" {
							label = hs.Host.ID
						}
						renderHostPill(hs.Host.ID, hs.Host.ID, label, app.isHostConnectingOrSyncing(hs.Host.ID))
					}
				})
		})
	})

	// Error banner above the stable data body: alerts stay at full opacity
	// while stale data beneath revalidates.
	ui.Dynamic(func() {
		app.usageRev.Get()
		app.themeRev.Get()
		app.settingsRev.Get()
		app.shellRev.Get()
		if app.usageErr == "" {
			return
		}
		spec := app.currentTheme()
		m := app.msgs()
		ui.Row().Key("usage-error-banner").
			Role(ui.RoleAlert).
			Style(
				s.Width(s.Fill),
				s.Padding(SpaceSnug, Space3),
				s.Gap(Space2),
				s.Align(s.Center),
				s.Radius(RadiusLG),
				s.BorderWidth(1),
				s.Background(spec.BadgeDeletion.Alpha(0.12)),
				s.BorderColor(spec.BadgeDeletion.Alpha(0.55)),
				transitionInlineBanner().attr(),
			).
			Children(func() {
				ui.Text(m.UsageErrorPrefix(app.usageErr)).Style(
					s.FontSize(12),
					s.TextColor(spec.BadgeDeletion),
					s.Grow(1),
					s.MinWidth(0),
				)
			})
	})

	// Stable data body: a refresh dims the already-shown data in place
	// (paint-only opacity, zero spatial shift) while the header spinner
	// signals progress.
	ui.Column().Key("usage-data-body").
		Style(
			s.Width(s.Fill),
			s.Gap(24),
			s.Opacity(func() float32 {
				app.usageRev.Get()
				if app.usageLoading && app.usageSummary != nil {
					return 0.58
				}
				return 1
			}),
			transitionOpacityFast().attr(),
		).
		Children(func() {
			ui.Dynamic(func() {
				app.usageRev.Get()
				app.themeRev.Get()
				app.settingsRev.Get()
				app.shellRev.Get()

				spec := app.currentTheme()
				m := app.msgs()
				summary := app.usageSummary

				// Cold initial load: the only dedicated loading card, since
				// there is no prior summary to keep shown.
				if summary == nil && app.usageLoading {
					c := ui.Current()
					ui.Row().Key("usage-loading-card").
						Role(ui.RoleStatus).
						Style(
							s.Width(s.Fill),
							s.Padding(Space4, Space4),
							s.Gap(Space3),
							s.Align(s.Center),
							s.Radius(RadiusXL),
							s.Background(s.Palette.Surface),
							s.BorderWidth(1),
							s.BorderColor(spec.Tokens.HairlineBorder),
						).
						Children(func() {
							renderInlineSpinnerBox(
								"usage-initial-spinner",
								16,
								s.Palette.Accent,
								s.Palette.TextMuted,
								"",
								app.shouldAnimateThinkingIn(c),
								c != nil && c.Preferences().ReduceMotion,
							)
							ui.Text(m.UsageLoading()).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
						})
					renderUsageFootnote(m)
					return
				}

				// Empty state stays mounted during revalidation so zeroed KPI
				// cards never flash in behind a refresh.
				if summary == nil || summary.Totals.Turns == 0 {
					// Avoid a misleading empty state when the initial RPC errored.
					if summary == nil && app.usageErr != "" {
						renderUsageFootnote(m)
						return
					}
					isFiltered := app.usageHarnessFilter != "" || app.usageHostFilter != ""
					title := m.UsageEmptyTitle()
					desc := m.UsageEmptyDesc()
					if isFiltered {
						title = m.UsageEmptyFilteredTitle()
						desc = m.UsageEmptyFilteredDesc()
					}
					ui.Column().Key("usage-empty-card").
						Style(
							s.Width(s.Fill),
							s.Align(s.Center),
							s.Justify(s.Center),
							s.Padding(Space6, Space5),
							s.Gap(Space2),
							s.Radius(RadiusXL),
							s.Background(s.Palette.Surface),
							s.BorderWidth(1),
							s.BorderColor(spec.Tokens.HairlineBorder),
						).
						Children(func() {
							renderMascotIfRoom(mascotEmpty, mascotPanelHeightDp, mascotPanelMinHeightDp, func() {
								ui.Icon(iconBarChart3).Style(
									s.Width(24),
									s.Height(24),
									s.TextColor(s.Palette.TextMuted),
								)
							})
							ui.Text(title).Style(
								s.FontSize(14),
								s.FontWeight(s.Bold),
								s.TextColor(s.Palette.Text),
								s.TextAlign(s.Center),
							)
							ui.Text(desc).Style(
								s.FontSize(12),
								s.TextColor(s.Palette.TextMuted),
								s.MaxWidth(460),
								s.TextAlign(s.Center),
							)
						})
					renderUsageFootnote(m)
					return
				}

				// 1. Three Hero KPI Cards
				app.renderUsageHeroKPIRow(spec, m, summary)

				// 2. Daily Activity Bar Chart Card
				if len(summary.Daily) > 0 {
					app.renderUsageDailyChartCard(spec, m, summary.Daily)
				}

				// 3. By Model Section
				if len(summary.ByModel) > 0 {
					app.renderUsageByModelSection(spec, m, summary.ByModel)
				}

				// 4. By Harness Section
				if len(summary.ByHarness) > 0 {
					app.renderUsageByHarnessSection(spec, m, summary)
				}

				// 5. By Project Section
				if len(summary.ByProject) > 0 {
					app.renderUsageByProjectSection(spec, m, summary)
				}

				// 6. Recent Sessions Section
				if len(summary.RecentSessions) > 0 {
					app.renderUsageRecentSessionsSection(spec, m, summary.RecentSessions)
				}

				// 7. Offline Transparency Footnote
				renderUsageFootnote(m)
			})
		})
}

// renderUsageFootnote draws the shared offline-transparency footnote.
func renderUsageFootnote(m locales.Messages) {
	ui.Text(m.UsageFootnote()).Key("usage-footnote").
		Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Padding(0, Space1))
}

func (app *App) renderUsageHeroKPIRow(spec ThemeSpec, m locales.Messages, summary *protocol.UsageSummaryResult) {
	totals := summary.Totals
	cardStyle := s.Of(
		s.Grow(1),
		s.MinWidth(180),
		s.Radius(RadiusXL),
		s.Background(s.Palette.Surface),
		s.BorderWidth(1),
		s.BorderColor(spec.Tokens.HairlineBorder),
		s.Padding(Space3, Space4),
		s.Gap(Space1),
	)

	ui.Row().Key("usage-kpi-row").
		Style(s.Width(s.Fill), s.Gap(Space3), s.Wrap(true)).
		Children(func() {
			// Card 1: Spend
			costSrc := totalsCostSource(totals)
			spendHero := client.FormatCostUSD(totals.CostUSD, costSrc)
			spendSub := formatUsageSpendSubline(m, totals)
			ui.Column().Key("usage-kpi-spend").Style(cardStyle).Children(func() {
				ui.Text(m.UsageKpiSpend()).Style(s.FontSize(12), s.FontWeight(500), s.TextColor(s.Palette.TextMuted))
				ui.Text(spendHero).Style(
					s.FontSize(22),
					s.FontWeight(s.Bold),
					s.FontFeatures("tnum"),
					s.TextColor(s.Palette.Text),
				)
				ui.Text(spendSub).Style(
					s.FontSize(11),
					s.FontFeatures("tnum"),
					s.TextColor(s.Palette.TextMuted),
					s.SingleLine(true),
					s.MinWidth(0),
				).TruncateMiddle().Tooltip(spendSub)
			})

			// Card 2: Total Tokens
			loc := app.effectiveLocale()
			tokensHero := client.FormatCompactTokensForLocale(totals.TotalTokens, loc)
			tokensSub := m.UsageKpiTokenBreakdown(
				client.FormatCompactTokensForLocale(totals.InputTokens, loc),
				client.FormatCompactTokensForLocale(totals.OutputTokens, loc),
				client.FormatCompactTokensForLocale(totals.CachedTokens, loc),
			)
			cachePct := int(math.Round(math.Max(0, math.Min(1, totals.CacheHitRate)) * 100))
			ui.Column().Key("usage-kpi-tokens").Style(cardStyle).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(SpaceTight)).Children(func() {
					ui.Text(m.UsageKpiTokens()).Style(s.FontSize(12), s.FontWeight(500), s.TextColor(s.Palette.TextMuted))
					ui.Spacer()
					if totals.CachedTokens > 0 || cachePct > 0 {
						ui.Text(m.UsageKpiCacheRate(cachePct)).Key("usage-kpi-cache-badge").Style(
							s.FontSize(10),
							s.FontWeight(s.Bold),
							s.FontFeatures("tnum"),
							s.TextColor(spec.Tokens.StatusDone),
							s.Background(spec.Tokens.StatusDone.Alpha(0.14)),
							s.Padding(1, 6),
							s.Radius(RadiusPill),
						)
					}
				})
				ui.Text(tokensHero).Style(
					s.FontSize(22),
					s.FontWeight(s.Bold),
					s.FontFeatures("tnum"),
					s.TextColor(s.Palette.Text),
				)
				ui.Text(tokensSub).Style(
					s.FontSize(11),
					s.FontFeatures("tnum"),
					s.TextColor(s.Palette.TextMuted),
					s.SingleLine(true),
					s.MinWidth(0),
				).TruncateMiddle().Tooltip(tokensSub)
			})

			// Card 3: Activity
			turnsHero := m.UsageKpiTurnsCount(int(totals.Turns))
			activitySub := m.UsageKpiSessionsModels(int(totals.Sessions), len(summary.ByModel))
			ui.Column().Key("usage-kpi-activity").Style(cardStyle).Children(func() {
				ui.Text(m.UsageKpiActivity()).Style(s.FontSize(12), s.FontWeight(500), s.TextColor(s.Palette.TextMuted))
				ui.Text(turnsHero).Style(
					s.FontSize(22),
					s.FontWeight(s.Bold),
					s.FontFeatures("tnum"),
					s.TextColor(s.Palette.Text),
				)
				ui.Text(activitySub).Style(
					s.FontSize(11),
					s.FontFeatures("tnum"),
					s.TextColor(s.Palette.TextMuted),
					s.SingleLine(true),
					s.MinWidth(0),
				).TruncateMiddle().Tooltip(activitySub)
			})
		})
}

func (app *App) renderUsageDailyChartCard(spec ThemeSpec, m locales.Messages, daily []protocol.UsageDailyPoint) {
	metric := app.effectiveUsageChartMetric()
	points := append([]protocol.UsageDailyPoint(nil), daily...)

	var maxTokens int64
	var maxCost float64
	for _, pt := range points {
		if pt.TotalTokens > maxTokens {
			maxTokens = pt.TotalTokens
		}
		if pt.CostUSD > maxCost {
			maxCost = pt.CostUSD
		}
	}

	peakStr := client.FormatCompactTokensForLocale(maxTokens, app.effectiveLocale())
	barCol := spec.UI.Accent
	if metric == "cost" {
		costSrc := ""
		if maxCost <= 0 {
			costSrc = protocol.UsageCostSourceUnknown
		}
		peakStr = client.FormatCostUSD(maxCost, costSrc)
		barCol = spec.Tokens.StatusDone
	}
	baselineCol := spec.Tokens.HairlineBorder
	emptyBarCol := spec.Tokens.SliderTrackBg

	ui.Column().Key("usage-daily-card").
		Style(
			s.Width(s.Fill),
			s.Radius(RadiusXL),
			s.Background(s.Palette.Surface),
			s.BorderWidth(1),
			s.BorderColor(spec.Tokens.HairlineBorder),
			s.Padding(Space3, Space4),
			s.Gap(SpaceSnug),
		).
		Children(func() {
			// Header: Title + Peak + Tokens/Cost toggle
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(Space2), s.Wrap(true)).Children(func() {
				ui.Row().Style(s.Align(s.Center), s.Gap(Space2), s.Grow(1), s.MinWidth(160)).Children(func() {
					ui.Text(m.UsageSecDaily()).Style(s.FontSize(13), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text))
					ui.Text(m.UsageChartPeak(peakStr)).Key("usage-daily-peak").Style(
						s.FontSize(11),
						s.FontFeatures("tnum"),
						s.TextColor(s.Palette.TextMuted),
						s.Background(spec.Tokens.SliderTrackBg),
						s.Padding(1, 6),
						s.Radius(RadiusSM),
					)
				})
				renderSegmentedControl("usage-chart-metric", []segmentedOption{
					{ID: "tokens", Label: m.UsageChartMetricTokens()},
					{ID: "cost", Label: m.UsageChartMetricCost()},
				}, func() string {
					app.usageRev.Get()
					return app.effectiveUsageChartMetric()
				}, func(next string) {
					app.setUsageChartMetric(next)
				})
			})

			// Custom bar chart canvas
			ui.Box().Key("usage-daily-chart").
				Style(s.Width(s.Fill), s.Height(112)).
				Draw(func(p *ui.Painter, r ui.Rect) {
					if r.W <= 0 || r.H <= 0 || len(points) == 0 {
						return
					}
					padTop := float32(6)
					padBottom := float32(4)
					baselineH := float32(1)
					plotH := max(float32(12), r.H-padTop-padBottom-baselineH)
					baselineY := r.Y + padTop + plotH

					// Faint horizontal baseline
					p.Fill(ui.Rect{X: r.X, Y: baselineY, W: r.W, H: baselineH}, baselineCol, 0)

					var maxVal float64
					if metric == "cost" {
						maxVal = maxCost
					} else {
						maxVal = float64(maxTokens)
					}

					n := len(points)
					slotW := r.W / float32(n)
					gap := min(float32(6), max(float32(2), slotW*0.24))
					barW := min(float32(28), max(float32(3), slotW-gap))

					for i, pt := range points {
						var val float64
						if metric == "cost" {
							val = pt.CostUSD
						} else {
							val = float64(pt.TotalTokens)
						}
						bx := r.X + float32(i)*slotW + (slotW-barW)/2
						if val <= 0 || maxVal <= 0 {
							stubH := float32(3)
							p.FillRadii(
								ui.Rect{X: bx, Y: baselineY - stubH, W: barW, H: stubH},
								[4]float32{2, 2, 0, 0},
								emptyBarCol,
							)
							continue
						}
						frac := float32(val / maxVal)
						if frac > 1 {
							frac = 1
						}
						barH := max(float32(5), plotH*frac)
						rad := min(float32(4), barW/2)
						p.FillRadii(
							ui.Rect{X: bx, Y: baselineY - barH, W: barW, H: barH},
							[4]float32{rad, rad, 0, 0},
							barCol,
						)
					}
				})

			// Start / Mid / End date axis labels
			ui.Row().Key("usage-daily-axis").Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
				multiYear := len(points) > 1 && dateYearPrefix(points[0].Date) != dateYearPrefix(points[len(points)-1].Date)
				labelStyle := s.Of(s.FontSize(11), s.FontFeatures("tnum"), s.TextColor(s.Palette.TextMuted))
				if len(points) == 1 {
					ui.Text(formatUsageDateLabel(points[0].Date, true)).Style(labelStyle)
					return
				}
				ui.Text(formatUsageDateLabel(points[0].Date, multiYear)).Style(labelStyle)
				ui.Spacer()
				if len(points) >= 3 {
					mid := points[len(points)/2]
					ui.Text(formatUsageDateLabel(mid.Date, multiYear)).Style(labelStyle)
					ui.Spacer()
				}
				ui.Text(formatUsageDateLabel(points[len(points)-1].Date, multiYear)).Style(labelStyle)
			})
		})
}

func (app *App) renderUsageByModelSection(spec ThemeSpec, m locales.Messages, models []protocol.UsageModelBreakdown) {
	renderSettingsSection("usage-by-model", m.UsageSecByModel(), "", func() {
		renderSettingsGroup("usage-by-model", func() {
			for i, item := range models {
				if i > 0 {
					renderSettingsRule()
				}
				brand := item.Brand
				if brand == "" {
					brand = protocol.ResolveModelBrand(item.Model, item.DisplayName, item.Provider, item.Harness)
				}
				name := strings.TrimSpace(item.DisplayName)
				if name == "" {
					name = strings.TrimSpace(item.Model)
				}
				if name == "" {
					name = m.UsageUnknownModel()
				}
				loc := app.effectiveLocale()
				barCol := spec.Tokens.IdentityPalette[i%len(spec.Tokens.IdentityPalette)]
				detail := m.UsageModelTokenDetail(
					int(item.Turns),
					client.FormatCompactTokensForLocale(item.InputTokens, loc),
					client.FormatCompactTokensForLocale(item.OutputTokens, loc),
					client.FormatCompactTokensForLocale(item.CachedTokens, loc),
				)
				if rate := client.FormatModelRatePerMTokForLocale(item.InputPricePerMTok, item.OutputPricePerMTok, loc); rate != "" {
					detail += " · " + rate
				}

				ui.Row().Key(fmt.Sprintf("usage-model-row-%d", i)).
					Style(
						s.Width(s.Fill),
						s.Padding(SpaceSnug, Space4),
						s.Gap(Space3),
						s.Align(s.Center),
					).
					Children(func() {
						renderBrandLogo(brand, 16)

						ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(Space1)).Children(func() {
							ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(SpaceTight)).Children(func() {
								ui.Text(name).Style(
									s.FontSize(13),
									s.FontWeight(600),
									s.SingleLine(true),
									s.MinWidth(0),
									s.TextColor(s.Palette.Text),
								).TruncateMiddle().Tooltip(name)
								if item.Harness != "" {
									_, shortName := harnessMarkAndShortName(item.Harness)
									ui.Text(shortName).Style(
										s.FontSize(10),
										s.FontWeight(500),
										s.SingleLine(true),
										s.NoShrink(true),
										s.TextColor(s.Palette.TextMuted),
										s.Background(spec.Tokens.SliderTrackBg),
										s.Padding(1, 6),
										s.Radius(RadiusSM),
									)
								}
							})
							renderUsageShareBar(item.TokenShare, barCol, spec.Tokens.SliderTrackBg)
							ui.Text(detail).Style(
								s.FontSize(11),
								s.FontFeatures("tnum"),
								s.SingleLine(true),
								s.MinWidth(0),
								s.TextColor(s.Palette.TextMuted),
							).TruncateMiddle().Tooltip(detail)
						})

						ui.Column().Style(s.NoShrink(true), s.Align(s.End), s.Gap(SpaceHair)).Children(func() {
							ui.Text(client.FormatCompactTokensForLocale(item.TotalTokens, app.effectiveLocale())).Style(
								s.FontSize(13),
								s.FontWeight(s.Bold),
								s.FontFeatures("tnum"),
								s.TextColor(s.Palette.Text),
							)
							ui.Row().Style(s.Align(s.Center), s.Gap(Space1)).Children(func() {
								renderUsageCostSourcePill(spec, m, item.CostSource)
								ui.Text(client.FormatCostUSD(item.CostUSD, item.CostSource)).Style(
									s.FontSize(12),
									s.FontFeatures("tnum"),
									s.TextColor(s.Palette.TextMuted),
								)
							})
						})
					})
			}
		})
	})
}

func (app *App) renderUsageByHarnessSection(spec ThemeSpec, m locales.Messages, summary *protocol.UsageSummaryResult) {
	renderSettingsSection("usage-by-harness", m.UsageSecByHarness(), "", func() {
		renderSettingsGroup("usage-by-harness", func() {
			for i, item := range summary.ByHarness {
				if i > 0 {
					renderSettingsRule()
				}
				brand := item.Brand
				if brand == "" {
					brand = protocol.ResolveHarnessBrand(item.Harness)
				}
				_, shortName := harnessMarkAndShortName(item.Harness)
				barCol := spec.Tokens.IdentityPalette[i%len(spec.Tokens.IdentityPalette)]
				detail := m.UsageTurnsSessionsDetail(int(item.Turns), int(item.Sessions))
				costSrc := ""
				if item.CostUSD <= 0 && summary.Totals.UnpricedTurns > 0 && summary.Totals.CostUSD <= 0 {
					costSrc = protocol.UsageCostSourceUnknown
				}

				ui.Row().Key(fmt.Sprintf("usage-harness-row-%s", item.Harness)).
					Style(
						s.Width(s.Fill),
						s.Padding(SpaceSnug, Space4),
						s.Gap(Space3),
						s.Align(s.Center),
					).
					Children(func() {
						renderBrandLogo(brand, 16)

						ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(Space1)).Children(func() {
							ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(Space2)).Children(func() {
								ui.Text(shortName).Style(
									s.FontSize(13),
									s.FontWeight(600),
									s.SingleLine(true),
									s.TextColor(s.Palette.Text),
								)
								ui.Text(detail).Style(
									s.FontSize(11),
									s.FontFeatures("tnum"),
									s.SingleLine(true),
									s.MinWidth(0),
									s.TextColor(s.Palette.TextMuted),
								).TruncateMiddle()
							})
							renderUsageShareBar(item.TokenShare, barCol, spec.Tokens.SliderTrackBg)
						})

						ui.Column().Style(s.NoShrink(true), s.Align(s.End), s.Gap(SpaceHair)).Children(func() {
							ui.Text(client.FormatCompactTokensForLocale(item.TotalTokens, app.effectiveLocale())).Style(
								s.FontSize(13),
								s.FontWeight(s.Bold),
								s.FontFeatures("tnum"),
								s.TextColor(s.Palette.Text),
							)
							ui.Text(client.FormatCostUSD(item.CostUSD, costSrc)).Style(
								s.FontSize(12),
								s.FontFeatures("tnum"),
								s.TextColor(s.Palette.TextMuted),
							)
						})
					})
			}
		})
	})
}

func (app *App) renderUsageByProjectSection(spec ThemeSpec, m locales.Messages, summary *protocol.UsageSummaryResult) {
	renderSettingsSection("usage-by-project", m.UsageSecByProject(), "", func() {
		renderSettingsGroup("usage-by-project", func() {
			for i, item := range summary.ByProject {
				if i > 0 {
					renderSettingsRule()
				}
				name := strings.TrimSpace(item.ProjectName)
				if name == "" {
					name = strings.TrimSpace(item.ProjectID)
				}
				if name == "" {
					name = m.UsageUnknownProject()
				}
				barCol := spec.Tokens.IdentityPalette[i%len(spec.Tokens.IdentityPalette)]
				detail := m.UsageTurnsSessionsDetail(int(item.Turns), int(item.Sessions))
				costSrc := ""
				if item.CostUSD <= 0 && summary.Totals.UnpricedTurns > 0 && summary.Totals.CostUSD <= 0 {
					costSrc = protocol.UsageCostSourceUnknown
				}

				ui.Row().Key(fmt.Sprintf("usage-project-row-%d", i)).
					Style(
						s.Width(s.Fill),
						s.Padding(SpaceSnug, Space4),
						s.Gap(Space3),
						s.Align(s.Center),
					).
					Children(func() {
						iconHash, iconB64 := app.projectIconForID(item.ProjectID)
						renderProjectBadge(spec, item.ProjectID, name, iconHash, iconB64, 20, 20, 9, 0, 0)

						ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(Space1)).Children(func() {
							ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(Space2)).Children(func() {
								ui.Text(name).Style(
									s.FontSize(13),
									s.FontWeight(600),
									s.SingleLine(true),
									s.MinWidth(0),
									s.TextColor(s.Palette.Text),
								).TruncateMiddle().Tooltip(name)
								ui.Text(detail).Style(
									s.FontSize(11),
									s.FontFeatures("tnum"),
									s.SingleLine(true),
									s.NoShrink(true),
									s.TextColor(s.Palette.TextMuted),
								)
							})
							renderUsageShareBar(item.TokenShare, barCol, spec.Tokens.SliderTrackBg)
						})

						ui.Column().Style(s.NoShrink(true), s.Align(s.End), s.Gap(SpaceHair)).Children(func() {
							ui.Text(client.FormatCompactTokensForLocale(item.TotalTokens, app.effectiveLocale())).Style(
								s.FontSize(13),
								s.FontWeight(s.Bold),
								s.FontFeatures("tnum"),
								s.TextColor(s.Palette.Text),
							)
							ui.Text(client.FormatCostUSD(item.CostUSD, costSrc)).Style(
								s.FontSize(12),
								s.FontFeatures("tnum"),
								s.TextColor(s.Palette.TextMuted),
							)
						})
					})
			}
		})
	})
}

func (app *App) renderUsageRecentSessionsSection(spec ThemeSpec, m locales.Messages, sessions []protocol.UsageRecentSession) {
	renderSettingsSection("usage-recent-sessions", m.UsageSecRecentSessions(), "", func() {
		renderSettingsGroup("usage-recent-sessions", func() {
			for i, rs := range sessions {
				rs := rs
				if i > 0 {
					renderSettingsRule()
				}
				brand := rs.Brand
				if brand == "" {
					brand = protocol.ResolveModelBrand(rs.Model, "", "", rs.Harness)
				}
				title := strings.TrimSpace(rs.Title)
				if title == "" {
					title = m.UsageUntitledSession()
				}
				modelLabel := strings.TrimSpace(rs.Model)
				if modelLabel == "" {
					modelLabel = m.UsageUnknownModel()
				}
				meta := m.UsageSessionMeta(modelLabel, int(rs.Turns))
				if pname := strings.TrimSpace(rs.ProjectName); pname != "" {
					meta += " · " + pname
				}

				canJump := app.findThreadByID(rs.SessionID) != nil
				row := ui.Row().Key(fmt.Sprintf("usage-session-row-%d", i)).
					Style(
						s.Width(s.Fill),
						s.Padding(SpaceSnug, Space4),
						s.Gap(Space3),
						s.Align(s.Center),
					)
				if canJump {
					row.Role(ui.RoleButton).
						Label(title).
						Tooltip(m.UsageJumpToSessionHint()).
						Focusable().
						Style(
							s.Cursor(s.CursorPointer),
							s.Hover(s.Background(s.Palette.SurfaceHover.Alpha(0.55))),
							s.Pressed(s.Background(s.Palette.SurfaceHover)),
							transitionInteractiveColors().attr(),
						)
					row.OnClick(func() {
						app.openUsageRecentSession(rs.SessionID)
					})
				}
				row.Children(func() {
					renderBrandLogo(brand, 16)

					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(SpaceHair)).Children(func() {
						ui.Text(title).Style(
							s.FontSize(13),
							s.FontWeight(600),
							s.SingleLine(true),
							s.MinWidth(0),
							s.TextColor(s.Palette.Text),
						).TruncateMiddle().Tooltip(title)
						ui.Text(meta).Style(
							s.FontSize(11),
							s.FontFeatures("tnum"),
							s.SingleLine(true),
							s.MinWidth(0),
							s.TextColor(s.Palette.TextMuted),
						).TruncateMiddle().Tooltip(meta)
					})

					ui.Column().Style(s.NoShrink(true), s.Align(s.End), s.Gap(SpaceHair)).Children(func() {
						ui.Text(client.FormatCompactTokensForLocale(rs.TotalTokens, app.effectiveLocale())).Style(
							s.FontSize(13),
							s.FontWeight(s.Bold),
							s.FontFeatures("tnum"),
							s.TextColor(s.Palette.Text),
						)
						ui.Row().Style(s.Align(s.Center), s.Gap(Space1)).Children(func() {
							renderUsageCostSourcePill(spec, m, rs.CostSource)
							ui.Text(client.FormatCostUSD(rs.CostUSD, rs.CostSource)).Style(
								s.FontSize(12),
								s.FontFeatures("tnum"),
								s.TextColor(s.Palette.TextMuted),
							)
						})
					})
				})
			}
		})
	})
}

func (app *App) openUsageRecentSession(sessionID string) {
	th := app.findThreadByID(sessionID)
	if th == nil {
		return
	}
	app.closeSettings()
	if th.ProjectID != "" && app.collapsedProjects != nil {
		app.collapsedProjects[th.ProjectID] = false
	}
	if strings.TrimSpace(ensureString(&app.sidebarQuery).Peek()) != "" && app.indexOfThread(th.ID) < 0 {
		ensureString(&app.sidebarQuery).Set("")
		app.rebuildFlatThreads()
	}
	app.selectActiveThread(th)
	app.notifyShell()
	app.notifySidebar()
	app.notifyTimeline()
}

func renderUsageShareBar(share float64, fillCol, trackCol s.Color) {
	clamped := float32(math.Max(0, math.Min(1, share)))
	pct := clamped * 100
	if clamped > 0 && pct < 2 {
		pct = 2
	}
	ui.Row().Style(
		s.Width(s.Fill),
		s.Height(4),
		s.Radius(RadiusPill),
		s.Background(trackCol),
		s.Overflow(s.Clip),
	).AccessHidden(true).Children(func() {
		if pct > 0 {
			ui.Box().Style(
				s.Width(s.Percent(pct)),
				s.Height(s.Fill),
				s.Radius(RadiusPill),
				s.Background(fillCol),
			)
		}
	})
}

func renderUsageCostSourcePill(spec ThemeSpec, m locales.Messages, costSource string) {
	switch strings.ToLower(strings.TrimSpace(costSource)) {
	case "", protocol.UsageCostSourceReported:
		return
	case protocol.UsageCostSourceEstimated:
		ui.Text(m.UsageCostSourceEstimated()).Style(
			s.FontSize(10),
			s.FontWeight(500),
			s.TextColor(s.Palette.TextMuted),
			s.Background(spec.Tokens.SliderTrackBg),
			s.Padding(1, 5),
			s.Radius(RadiusSM),
		)
	case protocol.UsageCostSourceMixed:
		ui.Text(m.UsageCostSourceMixed()).Style(
			s.FontSize(10),
			s.FontWeight(600),
			s.TextColor(spec.Tokens.StatusApproval),
			s.Background(spec.Tokens.StatusApproval.Alpha(0.14)),
			s.Padding(1, 5),
			s.Radius(RadiusSM),
		)
	case protocol.UsageCostSourceUnknown:
		ui.Text(m.UsageCostSourceUnknown()).Style(
			s.FontSize(10),
			s.FontWeight(500),
			s.TextColor(s.Palette.TextMuted),
			s.Background(spec.Tokens.SliderTrackBg),
			s.Padding(1, 5),
			s.Radius(RadiusSM),
		)
	}
}

func totalsCostSource(t protocol.UsageTotals) string {
	switch {
	case t.ReportedCostUSD > 0 && t.EstimatedCostUSD > 0:
		return protocol.UsageCostSourceMixed
	case t.ReportedCostUSD > 0:
		return protocol.UsageCostSourceReported
	case t.EstimatedCostUSD > 0:
		return protocol.UsageCostSourceEstimated
	case t.UnpricedTurns > 0 && t.CostUSD <= 0:
		return protocol.UsageCostSourceUnknown
	default:
		return ""
	}
}

func formatUsageSpendSubline(m locales.Messages, t protocol.UsageTotals) string {
	var parts []string
	if t.ReportedCostUSD > 0 {
		parts = append(parts, m.UsageKpiReportedSub(client.FormatCostUSD(t.ReportedCostUSD, protocol.UsageCostSourceReported)))
	}
	if t.EstimatedCostUSD > 0 {
		parts = append(parts, m.UsageKpiEstimatedSub(client.FormatCostUSD(t.EstimatedCostUSD, protocol.UsageCostSourceEstimated)))
	}
	if t.UnpricedTurns > 0 {
		parts = append(parts, m.UsageKpiUnpricedTurns(int(t.UnpricedTurns)))
	}
	if len(parts) == 0 {
		return m.UsageKpiReportedSub(client.FormatCostUSD(0, protocol.UsageCostSourceReported))
	}
	return strings.Join(parts, " · ")
}

func dateYearPrefix(date string) string {
	if len(date) >= 4 {
		return date[:4]
	}
	return date
}

func formatUsageDateLabel(date string, includeYear bool) string {
	if includeYear || len(date) < 10 {
		return date
	}
	return date[5:]
}

// -----------------------------------------------------------------------------
// Deterministic Offline Sample Data (used only when app.pool == nil)
// -----------------------------------------------------------------------------

type sampleUsageEntry struct {
	dayOffset   int // days ago (0 = today)
	sessionID   string
	title       string
	projectID   string
	projectName string
	harness     protocol.HarnessKind
	model       string
	displayName string
	provider    string
	turns       int64
	input       int64
	output      int64
	cached      int64
	costUSD     float64
	costSource  string
}

func buildSampleUsageSummary(
	rng protocol.UsageRange,
	harnessFilter protocol.HarnessKind,
	now time.Time,
	tzOffsetMin int,
) protocol.UsageSummaryResult {
	if !rng.Valid() {
		rng = protocol.UsageRange30D
	}
	loc := time.FixedZone("local", tzOffsetMin*60)
	localNow := now.In(loc)
	todayStart := time.Date(localNow.Year(), localNow.Month(), localNow.Day(), 0, 0, 0, 0, loc)

	var maxDaysAgo int
	var dailySpan int
	switch rng {
	case protocol.UsageRangeToday:
		maxDaysAgo = 0
		dailySpan = 1
	case protocol.UsageRange7D:
		maxDaysAgo = 6
		dailySpan = 7
	case protocol.UsageRange30D:
		maxDaysAgo = 29
		dailySpan = 14
	default: // UsageRangeAll
		maxDaysAgo = 90
		dailySpan = 21
	}

	entries := []sampleUsageEntry{
		{
			dayOffset: 0, sessionID: "sess-ssh-pinning", title: "SSH keepalive & Ed25519 pinning",
			projectID: "proj-api", projectName: "api-srv", harness: protocol.HarnessOMP,
			model: "anthropic/claude-opus-4-6", displayName: "Claude Opus 4.6", provider: "anthropic",
			turns: 6, input: 42_000, output: 18_400, cached: 128_000, costUSD: 2.18, costSource: protocol.UsageCostSourceReported,
		},
		{
			dayOffset: 0, sessionID: "sess-mygo-smoke", title: "MyGo D3D11 120Hz smoke check",
			projectID: "proj-skein", projectName: "skein", harness: protocol.HarnessCodex,
			model: "gpt-5.3-codex", displayName: "GPT-5.3 Codex", provider: "openai",
			turns: 4, input: 96_000, output: 11_200, cached: 64_000, costUSD: 0.74, costSource: protocol.UsageCostSourceEstimated,
		},
		{
			dayOffset: 2, sessionID: "sess-agy-acp", title: "Antigravity ACP stdio adapter",
			projectID: "proj-trainer", projectName: "trainer", harness: protocol.HarnessAntigravity,
			model: "gemini-4-neon", displayName: "Gemini 4 Neon", provider: "google",
			turns: 5, input: 54_000, output: 15_600, cached: 82_000, costUSD: 0.92, costSource: protocol.UsageCostSourceEstimated,
		},
		{
			dayOffset: 3, sessionID: "sess-droid-acp", title: "Factory Droid autonomy & ACP parity",
			projectID: "proj-skein", projectName: "skein", harness: protocol.HarnessDroid,
			model: "anthropic/claude-sonnet-4-5", displayName: "Claude Sonnet 4.5", provider: "anthropic",
			turns: 4, input: 44_000, output: 12_600, cached: 74_000, costUSD: 0.68, costSource: protocol.UsageCostSourceReported,
		},
		{
			dayOffset: 4, sessionID: "sess-ssh-pinning", title: "SSH keepalive & Ed25519 pinning",
			projectID: "proj-api", projectName: "api-srv", harness: protocol.HarnessOMP,
			model: "anthropic/claude-opus-4-6", displayName: "Claude Opus 4.6", provider: "anthropic",
			turns: 8, input: 68_000, output: 24_000, cached: 196_000, costUSD: 3.12, costSource: protocol.UsageCostSourceReported,
		},
		{
			dayOffset: 5, sessionID: "sess-opencode-lint", title: "Static design token lint pass",
			projectID: "proj-skein", projectName: "skein", harness: protocol.HarnessOpenCode,
			model: "deepseek-r1", displayName: "DeepSeek R1", provider: "deepseek",
			turns: 3, input: 31_000, output: 9_800, cached: 22_000, costUSD: 0.24, costSource: protocol.UsageCostSourceEstimated,
		},
		{
			dayOffset: 9, sessionID: "sess-mygo-smoke", title: "MyGo D3D11 120Hz smoke check",
			projectID: "proj-skein", projectName: "skein", harness: protocol.HarnessCodex,
			model: "gpt-5.3-codex", displayName: "GPT-5.3 Codex", provider: "openai",
			turns: 11, input: 240_000, output: 31_500, cached: 175_000, costUSD: 1.96, costSource: protocol.UsageCostSourceEstimated,
		},
		{
			dayOffset: 12, sessionID: "sess-agy-acp", title: "Antigravity ACP stdio adapter",
			projectID: "proj-trainer", projectName: "trainer", harness: protocol.HarnessAntigravity,
			model: "gemini-4-neon", displayName: "Gemini 4 Neon", provider: "google",
			turns: 7, input: 88_000, output: 21_000, cached: 110_000, costUSD: 1.38, costSource: protocol.UsageCostSourceReported,
		},
		{
			dayOffset: 18, sessionID: "sess-opencode-lint", title: "Static design token lint pass",
			projectID: "proj-skein", projectName: "skein", harness: protocol.HarnessOpenCode,
			model: "deepseek-r1", displayName: "DeepSeek R1", provider: "deepseek",
			turns: 5, input: 48_000, output: 14_200, cached: 36_000, costUSD: 0.39, costSource: protocol.UsageCostSourceEstimated,
		},
		{
			dayOffset: 38, sessionID: "sess-archive-relay", title: "E2EE blind relay handshake audit",
			projectID: "proj-api", projectName: "api-srv", harness: protocol.HarnessOMP,
			model: "anthropic/claude-opus-4-6", displayName: "Claude Opus 4.6", provider: "anthropic",
			turns: 14, input: 112_000, output: 39_000, cached: 340_000, costUSD: 4.85, costSource: protocol.UsageCostSourceReported,
		},
	}

	out := protocol.UsageSummaryResult{
		Range:          rng,
		To:             now.UTC(),
		ByModel:        []protocol.UsageModelBreakdown{},
		ByHarness:      []protocol.UsageHarnessBreakdown{},
		ByProject:      []protocol.UsageProjectBreakdown{},
		Daily:          []protocol.UsageDailyPoint{},
		RecentSessions: []protocol.UsageRecentSession{},
		PricingSource:  protocol.UsagePricingSourceOnline,
		GeneratedAt:    now.UTC(),
	}
	if rng != protocol.UsageRangeAll {
		from := todayStart.AddDate(0, 0, -maxDaysAgo).UTC()
		out.From = &from
	}

	type modelKey struct {
		model   string
		harness protocol.HarnessKind
	}
	modelMap := make(map[modelKey]*protocol.UsageModelBreakdown)
	modelSess := make(map[modelKey]map[string]bool)
	harnessMap := make(map[protocol.HarnessKind]*protocol.UsageHarnessBreakdown)
	harnessSess := make(map[protocol.HarnessKind]map[string]bool)
	projectMap := make(map[string]*protocol.UsageProjectBreakdown)
	projectSess := make(map[string]map[string]bool)
	sessionMap := make(map[string]*protocol.UsageRecentSession)
	allSess := make(map[string]bool)
	dailyMap := make(map[string]*protocol.UsageDailyPoint)

	for d := dailySpan - 1; d >= 0; d-- {
		dt := todayStart.AddDate(0, 0, -d).Format("2006-01-02")
		dailyMap[dt] = &protocol.UsageDailyPoint{Date: dt}
	}

	var cacheDenom int64
	for _, e := range entries {
		if e.dayOffset > maxDaysAgo {
			continue
		}
		if harnessFilter != "" && e.harness != harnessFilter {
			continue
		}
		tok := protocol.TokenUsage{
			InputTokens:  e.input,
			OutputTokens: e.output,
			CachedTokens: e.cached,
		}
		totalTok := protocol.EffectiveTotalTokens(e.harness, tok)
		ts := todayStart.AddDate(0, 0, -e.dayOffset).Add(10 * time.Hour).UTC()

		out.Totals.Turns += e.turns
		out.Totals.InputTokens += e.input
		out.Totals.OutputTokens += e.output
		out.Totals.CachedTokens += e.cached
		out.Totals.TotalTokens += totalTok
		out.Totals.CostUSD += e.costUSD
		if e.costSource == protocol.UsageCostSourceReported {
			out.Totals.ReportedCostUSD += e.costUSD
		} else {
			out.Totals.EstimatedCostUSD += e.costUSD
		}
		if e.harness == protocol.HarnessCodex {
			cacheDenom += max(e.input, e.cached)
		} else {
			cacheDenom += e.input + e.cached
		}
		allSess[e.sessionID] = true

		mk := modelKey{model: e.model, harness: e.harness}
		mb, ok := modelMap[mk]
		if !ok {
			mb = &protocol.UsageModelBreakdown{
				Model:       e.model,
				DisplayName: e.displayName,
				Provider:    e.provider,
				Brand:       protocol.ResolveModelBrand(e.model, e.displayName, e.provider, e.harness),
				Harness:     e.harness,
				LastUsedAt:  ts,
			}
			if pricing, matched := protocol.LookupModelPricing(e.model); matched {
				mb.InputPricePerMTok = pricing.InputPerMTok
				mb.OutputPricePerMTok = pricing.OutputPerMTok
				mb.CacheReadPricePerMTok = pricing.CacheReadPerMTok
				mb.CacheWritePricePerMTok = pricing.CacheWritePerMTok
				mb.PricingSource = protocol.UsagePricingSourceOnline
			}
			modelMap[mk] = mb
			modelSess[mk] = make(map[string]bool)
		}
		mb.Turns += e.turns
		mb.InputTokens += e.input
		mb.OutputTokens += e.output
		mb.CachedTokens += e.cached
		mb.TotalTokens += totalTok
		mb.CostUSD += e.costUSD
		mb.CostSource = protocol.CombineCostSources(mb.CostSource, e.costSource)
		if ts.After(mb.LastUsedAt) {
			mb.LastUsedAt = ts
		}
		modelSess[mk][e.sessionID] = true

		hb, ok := harnessMap[e.harness]
		if !ok {
			hb = &protocol.UsageHarnessBreakdown{
				Harness: e.harness,
				Brand:   protocol.ResolveHarnessBrand(e.harness),
			}
			harnessMap[e.harness] = hb
			harnessSess[e.harness] = make(map[string]bool)
		}
		hb.Turns += e.turns
		hb.TotalTokens += totalTok
		hb.CostUSD += e.costUSD
		harnessSess[e.harness][e.sessionID] = true

		pb, ok := projectMap[e.projectID]
		if !ok {
			pb = &protocol.UsageProjectBreakdown{
				ProjectID:   e.projectID,
				ProjectName: e.projectName,
			}
			projectMap[e.projectID] = pb
			projectSess[e.projectID] = make(map[string]bool)
		}
		pb.Turns += e.turns
		pb.TotalTokens += totalTok
		pb.CostUSD += e.costUSD
		projectSess[e.projectID][e.sessionID] = true

		rs, ok := sessionMap[e.sessionID]
		if !ok {
			rs = &protocol.UsageRecentSession{
				SessionID:   e.sessionID,
				Title:       e.title,
				ProjectID:   e.projectID,
				ProjectName: e.projectName,
				Harness:     e.harness,
				Model:       e.model,
				Brand:       protocol.ResolveModelBrand(e.model, e.displayName, e.provider, e.harness),
				LastUsedAt:  ts,
			}
			sessionMap[e.sessionID] = rs
		}
		rs.Turns += e.turns
		rs.TotalTokens += totalTok
		rs.CostUSD += e.costUSD
		rs.CostSource = protocol.CombineCostSources(rs.CostSource, e.costSource)
		if ts.After(rs.LastUsedAt) {
			rs.LastUsedAt = ts
		}

		dt := todayStart.AddDate(0, 0, -e.dayOffset).Format("2006-01-02")
		dp, ok := dailyMap[dt]
		if !ok {
			dp = &protocol.UsageDailyPoint{Date: dt}
			dailyMap[dt] = dp
		}
		dp.Turns += e.turns
		dp.InputTokens += e.input
		dp.OutputTokens += e.output
		dp.CachedTokens += e.cached
		dp.TotalTokens += totalTok
		dp.CostUSD += e.costUSD
	}

	out.Totals.Sessions = int64(len(allSess))
	if cacheDenom > 0 && out.Totals.CachedTokens > 0 {
		rate := float64(out.Totals.CachedTokens) / float64(cacheDenom)
		if rate > 1 {
			rate = 1
		}
		out.Totals.CacheHitRate = rate
	}

	for mk, mb := range modelMap {
		mb.Sessions = int64(len(modelSess[mk]))
		if out.Totals.TotalTokens > 0 {
			mb.TokenShare = float64(mb.TotalTokens) / float64(out.Totals.TotalTokens)
		}
		if out.Totals.CostUSD > 0 {
			mb.CostShare = mb.CostUSD / out.Totals.CostUSD
		}
		out.ByModel = append(out.ByModel, *mb)
	}
	sort.Slice(out.ByModel, func(i, j int) bool {
		if out.ByModel[i].CostUSD != out.ByModel[j].CostUSD {
			return out.ByModel[i].CostUSD > out.ByModel[j].CostUSD
		}
		return out.ByModel[i].TotalTokens > out.ByModel[j].TotalTokens
	})

	for hk, hb := range harnessMap {
		hb.Sessions = int64(len(harnessSess[hk]))
		if out.Totals.TotalTokens > 0 {
			hb.TokenShare = float64(hb.TotalTokens) / float64(out.Totals.TotalTokens)
		}
		if out.Totals.CostUSD > 0 {
			hb.CostShare = hb.CostUSD / out.Totals.CostUSD
		}
		out.ByHarness = append(out.ByHarness, *hb)
	}
	sort.Slice(out.ByHarness, func(i, j int) bool {
		if out.ByHarness[i].CostUSD != out.ByHarness[j].CostUSD {
			return out.ByHarness[i].CostUSD > out.ByHarness[j].CostUSD
		}
		return out.ByHarness[i].TotalTokens > out.ByHarness[j].TotalTokens
	})

	for pid, pb := range projectMap {
		pb.Sessions = int64(len(projectSess[pid]))
		if out.Totals.TotalTokens > 0 {
			pb.TokenShare = float64(pb.TotalTokens) / float64(out.Totals.TotalTokens)
		}
		out.ByProject = append(out.ByProject, *pb)
	}
	sort.Slice(out.ByProject, func(i, j int) bool {
		if out.ByProject[i].CostUSD != out.ByProject[j].CostUSD {
			return out.ByProject[i].CostUSD > out.ByProject[j].CostUSD
		}
		return out.ByProject[i].TotalTokens > out.ByProject[j].TotalTokens
	})

	for _, rs := range sessionMap {
		out.RecentSessions = append(out.RecentSessions, *rs)
	}
	sort.Slice(out.RecentSessions, func(i, j int) bool {
		if !out.RecentSessions[i].LastUsedAt.Equal(out.RecentSessions[j].LastUsedAt) {
			return out.RecentSessions[i].LastUsedAt.After(out.RecentSessions[j].LastUsedAt)
		}
		return out.RecentSessions[i].CostUSD > out.RecentSessions[j].CostUSD
	})

	if out.Totals.Turns > 0 {
		for _, dp := range dailyMap {
			out.Daily = append(out.Daily, *dp)
		}
		sort.Slice(out.Daily, func(i, j int) bool {
			return out.Daily[i].Date < out.Daily[j].Date
		})
	}

	return out
}
