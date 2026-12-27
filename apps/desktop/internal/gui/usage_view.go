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

type pendingUsageQuotasOutcome struct {
	seq     uint64
	quotas  *protocol.UsageQuotasResult
	errText string
	silent  bool
}

func (app *App) isUsagePageVisible() bool {
	return app != nil && app.settingsOpen && app.settingsPage == settingsPageUsage && app.securityAlert == nil
}

// IsUsageQuotasDrawerOpen reports whether the Subscription Quotas slide-over drawer is open.
func (app *App) IsUsageQuotasDrawerOpen() bool {
	return app != nil && ensureBool(&app.usageQuotasDrawerOpen).Peek()
}

func (app *App) isUsageQuotasDrawerVisible() bool {
	return app.isUsagePageVisible() && app.IsUsageQuotasDrawerOpen()
}

func (app *App) openUsageQuotasDrawer() {
	if app == nil || app.securityAlert != nil {
		return
	}
	ensureBool(&app.usageQuotasDrawerOpen).Set(true)
	app.refreshUsageQuotasAsync() // forceRefresh=false (respects daemon TTL / disk cache)
	app.notifyUsage()
	app.notifyOverlay()
}

func (app *App) closeUsageQuotasDrawer() {
	if app == nil || !ensureBool(&app.usageQuotasDrawerOpen).Peek() {
		return
	}
	ensureBool(&app.usageQuotasDrawerOpen).Set(false)
	app.notifyUsage()
	app.notifyOverlay()
}

func (app *App) usageActiveFilterLabel() string {
	if app == nil {
		return ""
	}
	var parts []string
	if app.usageHarnessFilter != "" {
		parts = append(parts, app.quotaHarnessLabel(app.usageHarnessFilter))
	}
	if hid := strings.TrimSpace(app.usageHostFilter); hid != "" {
		hostName := hid
		for _, hs := range app.hosts {
			if strings.TrimSpace(hs.Host.ID) == hid {
				if n := strings.TrimSpace(hs.Host.Name); n != "" {
					hostName = n
				}
				break
			}
		}
		parts = append(parts, hostName)
	}
	return strings.Join(parts, " · ")
}

func (app *App) clearUsageFilters() {
	if app == nil {
		return
	}
	if app.usageHarnessFilter == "" && strings.TrimSpace(app.usageHostFilter) == "" {
		return
	}
	app.usageHarnessFilter = ""
	app.usageHostFilter = ""
	if app.pool != nil {
		app.usageQuotas = app.projectUsageQuotasFromHosts(app.hosts)
	}
	app.refreshUsageSummaryAsync()
	if app.isUsageQuotasDrawerVisible() {
		app.refreshUsageQuotasAsync()
	}
}

func (app *App) triggerUsageHeaderRefresh() {
	if app == nil || app.usageLoading || app.isUsageRefreshLocked() {
		return
	}
	app.refreshUsageSummaryAsyncWithOptions(true)
	if app.isUsageQuotasDrawerVisible() {
		app.refreshUsageQuotasAsyncWithOptions(true)
	}
}

// usageQuotasAlertSeverity inspects already-loaded (cached or live-pushed)
// visible quota windows for the current harness filter and returns the highest
// alert status (QuotaWindowExhausted > QuotaWindowWarning), or "" if healthy
// or not yet loaded.
func (app *App) usageQuotasAlertSeverity() string {
	if app == nil || app.usageQuotas == nil {
		return ""
	}
	now := app.clockNow()
	if now.IsZero() {
		now = time.Now()
	}
	visible, _ := client.FilterUsageQuotaEntries(app.usageQuotas.Entries, app.usageHarnessFilter)
	var worst string
	for _, entry := range visible {
		windows := protocol.ApplyElapsedQuotaResets(entry.Windows, entry.FetchedAt, now)
		for _, w := range windows {
			isResetPending := w.Status == protocol.QuotaWindowResetPending ||
				(w.NotReadSince != nil && !w.NotReadSince.IsZero())
			if isResetPending || w.Unlimited {
				continue
			}
			st := w.Status
			if st == "" {
				st = protocol.ComputeQuotaWindowStatus(w.UsedPercent, w.HasPercent, w.NotReadSince)
			}
			if w.HasPercent && protocol.ClampPercent(w.RemainingPercent) <= 0 {
				st = protocol.QuotaWindowExhausted
			}
			if st == protocol.QuotaWindowExhausted {
				return protocol.QuotaWindowExhausted
			}
			if st == protocol.QuotaWindowWarning {
				worst = protocol.QuotaWindowWarning
			}
		}
	}
	return worst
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
	if app.isUsageQuotasDrawerVisible() {
		app.refreshUsageQuotasAsync()
	}
}

func (app *App) setUsageHostFilter(hostID string) {
	hostID = strings.TrimSpace(hostID)
	if app.usageHostFilter == hostID {
		return
	}
	app.usageHostFilter = hostID
	if app.pool != nil {
		app.usageQuotas = app.projectUsageQuotasFromHosts(app.hosts)
	}
	app.refreshUsageSummaryAsync()
	if app.isUsageQuotasDrawerVisible() {
		app.refreshUsageQuotasAsync()
	}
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

// isUsageQuotasBusy reports whether either an RPC request or a daemon-side
// background harness quota probe is currently in flight.
func (app *App) isUsageQuotasBusy() bool {
	if app == nil {
		return false
	}
	return app.usageQuotasLoading || (app.usageQuotas != nil && app.usageQuotas.Refreshing)
}

// refreshUsageQuotasAsync loads harness-delegated subscription quotas independently
// from local SQLite usage summary queries so slow CLI probes never block local stats.
func (app *App) refreshUsageQuotasAsync() {
	app.refreshUsageQuotasAsyncInternal(false, false)
}

func (app *App) refreshUsageQuotasAsyncWithOptions(force bool) {
	app.refreshUsageQuotasAsyncInternal(force, false)
}

func (app *App) refreshUsageQuotasSilentAsync() {
	app.refreshUsageQuotasAsyncInternal(false, true)
}

func (app *App) refreshUsageQuotasAsyncInternal(force bool, silent bool) {
	if app == nil {
		return
	}
	if silent {
		if app.usageQuotasLoading || app.usageQuotasRefreshInFlight || app.isUsageRefreshLocked() {
			return
		}
		force = false
	}

	now := app.clockNow()
	if now.IsZero() {
		now = time.Now()
	}

	if app.pool == nil {
		app.usageQuotasReqSeq++
		sample := buildSampleUsageQuotas(now)
		app.usageQuotas = &sample
		app.usageQuotasLoading = false
		app.usageQuotasRefreshInFlight = false
		app.usageQuotasErr = ""
		app.notifyUsage()
		return
	}

	app.usageQuotasReqSeq++
	reqSeq := app.usageQuotasReqSeq
	harness := app.usageHarnessFilter
	hostID := strings.TrimSpace(app.usageHostFilter)
	msgs := app.msgs()

	app.usageQuotasRefreshInFlight = true
	if !silent || app.usageQuotas == nil {
		app.usageQuotasLoading = true
		app.usageQuotasErr = ""
		app.notifyUsage()
	}

	app.bgWG.Add(1)
	go func(seq uint64, h protocol.HarnessKind, hid string, forceRefresh bool, isSilent bool, m locales.Messages) {
		defer app.bgWG.Done()
		ctx, cancel := context.WithTimeout(app.bgCtx, 10*time.Second)
		defer cancel()

		params := protocol.UsageQuotasParams{
			Harness:      h,
			ForceRefresh: forceRefresh,
		}
		var (
			res protocol.UsageQuotasResult
			err error
		)
		if hid != "" {
			res, err = app.pool.GetUsageQuotas(ctx, hid, params)
		} else {
			res, err = app.pool.GetAllHostsUsageQuotas(ctx, params)
		}

		outcome := &pendingUsageQuotasOutcome{seq: seq, silent: isSilent}
		if err != nil {
			if ctx.Err() != nil && app.bgCtx.Err() != nil {
				return
			}
			outcome.errText = localizeRPCErrorWith(m, err)
		} else {
			cp := protocol.CloneUsageQuotasResult(&res)
			outcome.quotas = cp
		}

		app.storePendingUsageQuotasOutcome(outcome)
		app.postUI(app.drainPendingUsageQuotasResult)
	}(reqSeq, harness, hostID, force, silent, msgs)
}

func (app *App) storePendingUsageQuotasOutcome(outcome *pendingUsageQuotasOutcome) {
	if app == nil || outcome == nil {
		return
	}
	app.usageMu.Lock()
	if app.pendingUsageQuotas == nil || outcome.seq >= app.pendingUsageQuotas.seq {
		app.pendingUsageQuotas = outcome
	}
	app.usageMu.Unlock()
}

func (app *App) drainPendingUsageQuotasResult() {
	if app == nil {
		return
	}
	app.usageMu.Lock()
	out := app.pendingUsageQuotas
	app.pendingUsageQuotas = nil
	app.usageMu.Unlock()
	if out == nil {
		return
	}
	if out.seq != app.usageQuotasReqSeq {
		return
	}
	app.usageQuotasRefreshInFlight = false
	app.usageQuotasLoading = false
	if out.errText != "" {
		if !out.silent || app.usageQuotas == nil {
			app.usageQuotasErr = out.errText
		}
	} else {
		app.usageQuotasErr = ""
		if app.pool != nil {
			// Pull any concurrent Pool projection (including NotifyUsageQuotasUpdated pushes
			// that may have arrived after GetUsageQuotas returned) so an older RPC response
			// never overwrites fresher live quota state.
			app.syncFromPoolIfNeeded()
			if projected := app.projectUsageQuotasFromHosts(app.hosts); projected != nil {
				app.usageQuotas = projected
			} else {
				app.usageQuotas = protocol.CloneUsageQuotasResult(out.quotas)
			}
		} else {
			app.usageQuotas = protocol.CloneUsageQuotasResult(out.quotas)
		}
	}
	app.notifyUsage()
}

func (app *App) projectUsageQuotasFromHosts(hosts []client.HostState) *protocol.UsageQuotasResult {
	if app == nil || len(hosts) == 0 {
		return nil
	}
	hostFilter := strings.TrimSpace(app.usageHostFilter)
	collected := make([]protocol.UsageQuotasResult, 0, len(hosts))
	for _, hs := range hosts {
		if hs.UsageQuotas == nil {
			continue
		}
		if hostFilter != "" && strings.TrimSpace(hs.Host.ID) != hostFilter {
			continue
		}
		collected = append(collected, *protocol.CloneUsageQuotasResult(hs.UsageQuotas))
	}
	if len(collected) == 0 {
		return nil
	}
	now := app.clockNow()
	if now.IsZero() {
		now = time.Now()
	}
	merged := client.MergeUsageQuotas(now.UTC(), collected...)
	return &merged
}

func (app *App) syncUsageQuotasFromHosts(hosts []client.HostState) bool {
	if app == nil || app.pool == nil {
		return false
	}
	projected := app.projectUsageQuotasFromHosts(hosts)
	if projected == nil {
		return false
	}
	if usageQuotasEqual(app.usageQuotas, projected) {
		return false
	}
	app.usageQuotas = projected
	app.usageQuotasErr = ""
	app.notifyUsage()
	return true
}

func usageQuotasEqual(a, b *protocol.UsageQuotasResult) bool {
	if a == nil || b == nil {
		return a == b
	}
	if a.HostID != b.HostID || a.Refreshing != b.Refreshing || len(a.Entries) != len(b.Entries) {
		return false
	}
	for i := range a.Entries {
		ea, eb := a.Entries[i], b.Entries[i]
		if ea.ID != eb.ID ||
			ea.HostID != eb.HostID ||
			ea.HostName != eb.HostName ||
			ea.Harness != eb.Harness ||
			ea.Provider != eb.Provider ||
			ea.DisplayName != eb.DisplayName ||
			ea.Brand != eb.Brand ||
			ea.AccountLabel != eb.AccountLabel ||
			ea.Plan != eb.Plan ||
			ea.Status != eb.Status ||
			ea.Refreshing != eb.Refreshing ||
			ea.Source != eb.Source ||
			ea.CreditsBalance != eb.CreditsBalance ||
			ea.CreditsUnlimited != eb.CreditsUnlimited ||
			ea.ResetCreditsAvail != eb.ResetCreditsAvail ||
			ea.Note != eb.Note ||
			ea.Error != eb.Error ||
			ea.ReadError != eb.ReadError ||
			ea.Stale != eb.Stale ||
			!equalTimePtr(ea.FetchedAt, eb.FetchedAt) ||
			len(ea.Windows) != len(eb.Windows) {
			return false
		}
		for j := range ea.Windows {
			wa, wb := ea.Windows[j], eb.Windows[j]
			if wa.ID != wb.ID ||
				wa.Group != wb.Group ||
				wa.GroupDescription != wb.GroupDescription ||
				wa.Label != wb.Label ||
				wa.WindowKind != wb.WindowKind ||
				wa.DurationMinutes != wb.DurationMinutes ||
				wa.UsedPercent != wb.UsedPercent ||
				wa.RemainingPercent != wb.RemainingPercent ||
				wa.HasPercent != wb.HasPercent ||
				wa.Unlimited != wb.Unlimited ||
				!equalFloatPtr(wa.AmountUsed, wb.AmountUsed) ||
				!equalFloatPtr(wa.AmountLimit, wb.AmountLimit) ||
				!equalFloatPtr(wa.AmountRemaining, wb.AmountRemaining) ||
				wa.Unit != wb.Unit ||
				wa.DisplayText != wb.DisplayText ||
				!equalTimePtr(wa.ResetsAt, wb.ResetsAt) ||
				!equalTimePtr(wa.NotReadSince, wb.NotReadSince) ||
				wa.Status != wb.Status ||
				wa.Note != wb.Note {
				return false
			}
		}
	}
	return true
}

func equalTimePtr(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Equal(*b)
}

func equalFloatPtr(a, b *float64) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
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
					if app.isUsageQuotasDrawerVisible() {
						app.refreshUsageQuotasSilentAsync()
						if app.usageQuotas != nil {
							app.notifyUsage()
						}
					}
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
		if app.isUsageQuotasDrawerVisible() {
			app.refreshUsageQuotasSilentAsync()
		}
		app.restartUsageAutoRefreshTicker()
	}
	if app.isUsageQuotasDrawerVisible() && app.usageQuotas != nil {
		app.notifyUsage()
	}
}

// -----------------------------------------------------------------------------
// Page: Usage & Spend Statistics (Local Skein Rollup)
// -----------------------------------------------------------------------------

func (app *App) renderSettingsUsagePage(spec ThemeSpec) {
	m := app.msgs()

	renderSettingsPageHeader(m.SettingsPageUsage(), m.SettingsPageUsageDesc(), func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(Space2), s.NoShrink(true)).Children(func() {
			quotasHovered := ui.NewSignal(false)
			quotasBtn := ui.ButtonBase().Key("btn-usage-quotas-open").
				Group().
				Label(m.UsageQuotasDrawerBtn()).
				Tooltip(m.UsageQuotasDrawerTooltip()).
				KeepFocus().
				OnHover(func(in bool) {
					quotasHovered.Set(in)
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
						return app.currentTheme().Tokens.HairlineBorder
					}),
					s.Cursor(s.CursorPointer),
					s.Hover(s.Background(s.Palette.SurfaceHover)),
					s.Pressed(s.Background(s.Palette.SurfacePressed)),
					transitionInteractiveColors().attr(),
				)
			quotasBtn.Children(func() {
				c := ui.Current()
				type quotasTriggerIconKey struct {
					busy         bool
					animate      bool
					reduceMotion bool
					themeRev     uint64
				}
				ui.DynamicOn(func() quotasTriggerIconKey {
					app.usageRev.Get()
					return quotasTriggerIconKey{
						busy:         app.isUsageQuotasBusy(),
						animate:      app.shouldAnimateThinkingIn(c),
						reduceMotion: c != nil && c.Preferences().ReduceMotion,
						themeRev:     app.themeRev.Get(),
					}
				}, func(k quotasTriggerIconKey) {
					if k.busy {
						renderInlineSpinnerBox(
							"usage-quotas-trigger-spinner",
							14,
							s.Palette.Accent,
							s.Palette.TextMuted,
							"",
							k.animate,
							k.reduceMotion,
						)
						return
					}
					gaugeBox := ui.Box().
						Style(s.Width(14), s.Height(14), s.NoShrink(true)).
						AccessHidden(true)
					ui.Effect(func() {
						quotasHovered.Get()
						gaugeBox.Repaint()
					})
					gaugeBox.Draw(func(p *ui.Painter, r ui.Rect) {
						col := s.Palette.TextMuted
						if quotasHovered.Peek() || p.Hovered() {
							col = s.Palette.Text
						}
						drawQuotaGaugeGlyph(p, r, col)
					})
				})
				ui.Text(m.UsageQuotasDrawerBtn()).Style(
					s.FontSize(12),
					s.FontWeight(600),
					s.TextColor(s.Palette.Text),
				)
				type quotaAlertDotKey struct {
					severity string
					themeRev uint64
				}
				ui.DynamicOn(func() quotaAlertDotKey {
					app.usageRev.Get()
					return quotaAlertDotKey{
						severity: app.usageQuotasAlertSeverity(),
						themeRev: app.themeRev.Get(),
					}
				}, func(k quotaAlertDotKey) {
					if k.severity == "" {
						return
					}
					curSpec := app.currentTheme()
					dotCol := curSpec.Tokens.StatusApproval
					if k.severity == protocol.QuotaWindowExhausted {
						dotCol = curSpec.Tokens.StatusFailed
					}
					ui.Box().Key("usage-quotas-alert-dot").Style(
						s.Width(6),
						s.Height(6),
						s.Radius(RadiusPill),
						s.Background(dotCol),
						s.NoShrink(true),
					).AccessHidden(true)
				})
			})
			quotasBtn.OnClick(func() {
				app.openUsageQuotasDrawer()
			})

			refreshBtn := ui.ButtonBase().Key("btn-usage-refresh").
				Group().
				Label(m.UsageRefreshBtn()).
				Tooltip(func() string {
					app.usageRev.Get()
					if app.usageLoading {
						return m.UsageLoading()
					}
					if ensureBool(&app.usageQuotasDrawerOpen).Get() {
						return m.UsageRefreshAllTooltip()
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
				app.triggerUsageHeaderRefresh()
			})
		})
	})

	// Filter Row: Time range segmented control + Harness filter pills + optional Host filter pills
	ui.Column().Key("usage-filters").Style(s.Width(s.Fill), s.Gap(SpaceSnug)).Children(func() {
		ui.Row().Key("usage-filter-primary-row").
			Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(Space3), s.Wrap(true)).
			Children(func() {
				app.renderSegmentedControl("usage-range", []segmentedOption{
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

				// Harness filter pills with brand logos (dynamically merged from hosts, usage data & canonical registry)
				ui.Row().Key("usage-harness-filters").
					Role(ui.RoleRadioGroup).
					Style(s.Align(s.Center), s.Gap(SpaceTight), s.Wrap(true)).
					Children(func() {
						ui.DynamicOn(func() string {
							app.usageRev.Get()
							app.shellRev.Get()
							app.settingsRev.Get()
							opts := app.usageHarnessFilterOptions()
							var b strings.Builder
							for _, o := range opts {
								b.WriteString(o.key)
								b.WriteByte(':')
								b.WriteString(o.label)
								b.WriteByte(':')
								b.WriteString(string(o.brand))
								b.WriteByte('|')
							}
							return b.String()
						}, func(_ string) {
							harnessOpts := app.usageHarnessFilterOptions()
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
										renderHarnessBrandBadge(opt.brand, opt.label, opt.kind, 13)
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

// -----------------------------------------------------------------------------
// Subscription Quotas Slide-Over Drawer (On-Demand, Zero Direct OAuth API Calls)
// -----------------------------------------------------------------------------

func (app *App) renderUsageQuotasDrawer(_ ThemeSpec) {
	open := ensureBool(&app.usageQuotasDrawerOpen)
	onSignalFall(open, func() {
		app.notifyUsage()
		app.notifyOverlay()
	})

	ui.DialogBase(open, func(backdrop, panel ui.Element) {
		c := ui.Current()
		titleBar := c.TitleBar()

		backdrop.Key("usage-quotas-drawer-backdrop").
			Style(
				s.Direction(s.Horizontal),
				s.Padding(0),
				s.Justify(s.End),
				s.Align(s.Stretch),
				transitionModalBackdrop().attr(),
				s.Background(func() s.Color {
					app.themeRev.Get()
					return app.currentTheme().Tokens.BackdropScrim
				}),
			).
			OnClick(func() {
				app.closeUsageQuotasDrawer()
			})
		backdrop.OverlayShortcut(0, ui.KeyEscape, func() {
			app.closeUsageQuotasDrawer()
		})

		panel.Key("usage-quotas-drawer").
			Role(ui.RoleDialog).
			Focusable().
			FocusRing(false).
			TabStop(false).
			AutoFocus().
			Label(func() string {
				app.settingsRev.Get()
				app.shellRev.Get()
				return app.msgs().UsageQuotasTitle()
			}).
			OnClick(func() {})
		animatePanelSlideEnter(app.motionEnabled, panel, 28, 0)
		panel.Style(
			s.Width(500),
			s.MaxWidth(s.Percent(92)),
			s.Height(s.Fill),
			s.BorderWidth(0, 0, 0, 1),
			s.Dynamic(func() s.Attr {
				app.themeRev.Get()
				curSpec := app.currentTheme()
				return s.Of(
					s.Background(curSpec.UI.Background),
					s.BorderColor(curSpec.Tokens.HairlineBorder),
					s.Shadow(s.BoxShadow{X: -8, Y: 0, Blur: 28, Spread: 0, Color: curSpec.Tokens.ModalShadow}),
				)
			}),
		)

		// Integrated titlebar clearance so the top-right close button never collides
		// with native macOS/Windows window buttons.
		ui.Show(func() bool {
			return computeTitleBarClearance(titleBar.Get()).Integrated
		}, func() {
			ui.Box().Key("usage-quotas-drawer-titlebar").
				Style(
					s.Height(func() s.Length {
						return s.Px(computeTitleBarClearance(titleBar.Get()).Height)
					}),
					s.Width(s.Fill),
					s.NoShrink(true),
				).
				DragWindow().
				AccessHidden(true)
		})

		// Sticky Drawer Header
		ui.Row().Key("usage-quotas-drawer-header").
			Style(
				s.Width(s.Fill),
				s.Padding(Space4, Space4, Space3, Space4),
				s.Align(s.Center),
				s.Gap(Space2),
				s.NoShrink(true),
			).
			Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(SpaceHair)).Children(func() {
					ui.Text(func() string {
						app.settingsRev.Get()
						app.shellRev.Get()
						return app.msgs().UsageQuotasTitle()
					}).Style(
						s.FontSize(15),
						s.FontWeight(s.Bold),
						s.TextColor(s.Palette.Text),
					)
					ui.Text(func() string {
						app.settingsRev.Get()
						app.shellRev.Get()
						return app.msgs().UsageQuotasSubtitle()
					}).Style(
						s.FontSize(11),
						s.TextColor(s.Palette.TextMuted),
					)
				})

				ui.Row().Style(s.NoShrink(true), s.Align(s.Center), s.Gap(Space1)).Children(func() {
					quotaRefreshBtn := ui.ButtonBase().Key("btn-usage-quotas-refresh").
						Group().
						Label(func() string {
							app.settingsRev.Get()
							app.shellRev.Get()
							return app.msgs().UsageQuotasRefreshLabel()
						}).
						Tooltip(func() string {
							app.usageRev.Get()
							app.settingsRev.Get()
							app.shellRev.Get()
							m := app.msgs()
							if app.isUsageQuotasBusy() {
								return m.UsageQuotasLoading()
							}
							return m.UsageQuotasRefreshLabel()
						}).
						KeepFocus().
						Disabled(func() bool {
							app.usageRev.Get()
							app.shellRev.Get()
							app.overlayRev.Get()
							return app.isUsageQuotasBusy() || app.isUsageRefreshLocked()
						}).
						Style(
							s.NoShrink(true),
							s.Width(28),
							s.Height(28),
							s.Align(s.Center),
							s.Justify(s.Center),
							s.Radius(RadiusMD),
							s.Background(s.Transparent),
							s.Cursor(s.CursorPointer),
							s.When(func() bool {
								app.usageRev.Get()
								app.shellRev.Get()
								app.overlayRev.Get()
								return app.isUsageQuotasBusy() || app.isUsageRefreshLocked()
							}, s.Cursor(s.CursorDefault)),
							s.Opacity(func() float32 {
								app.usageRev.Get()
								app.shellRev.Get()
								app.overlayRev.Get()
								if !app.isUsageQuotasBusy() && app.isUsageRefreshLocked() {
									return 0.45
								}
								return 1
							}),
							s.Hover(s.Background(s.Palette.SurfaceHover)),
							s.Pressed(s.Background(s.Palette.SurfacePressed)),
							transitionInteractiveColors().attr(),
						)
					quotaRefreshBtn.Children(func() {
						type quotaRefreshIconKey struct {
							loading      bool
							animate      bool
							reduceMotion bool
							themeRev     uint64
						}
						ui.DynamicOn(func() quotaRefreshIconKey {
							app.usageRev.Get()
							return quotaRefreshIconKey{
								loading:      app.isUsageQuotasBusy(),
								animate:      app.shouldAnimateThinkingIn(c),
								reduceMotion: c != nil && c.Preferences().ReduceMotion,
								themeRev:     app.themeRev.Get(),
							}
						}, func(k quotaRefreshIconKey) {
							if k.loading {
								renderInlineSpinnerBox(
									"usage-quotas-refresh-spinner",
									14,
									s.Palette.Accent,
									s.Palette.TextMuted,
									"",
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
					})
					quotaRefreshBtn.OnClick(func() {
						if !app.isUsageQuotasBusy() && !app.isUsageRefreshLocked() {
							app.refreshUsageQuotasAsyncWithOptions(true)
						}
					})

					closeBtn := ui.ButtonBase().Key("btn-usage-quotas-close").
						Group().
						Label(func() string {
							app.settingsRev.Get()
							app.shellRev.Get()
							return app.msgs().RemoteModalClose()
						}).
						Tooltip(func() string {
							app.settingsRev.Get()
							app.shellRev.Get()
							return app.msgs().RemoteModalClose()
						}).
						KeepFocus().
						Style(
							s.NoShrink(true),
							s.Width(28),
							s.Height(28),
							s.Align(s.Center),
							s.Justify(s.Center),
							s.Radius(RadiusMD),
							s.Background(s.Transparent),
							s.Cursor(s.CursorPointer),
							s.Hover(s.Background(s.Palette.SurfaceHover)),
							s.Pressed(s.Background(s.Palette.SurfacePressed)),
							transitionInteractiveColors().attr(),
						)
					closeBtn.Children(func() {
						ui.Text("✕").Style(
							s.FontSize(12),
							s.TextColor(s.Palette.TextMuted),
							s.GroupHover(s.TextColor(s.Palette.Text)),
						)
					})
					closeBtn.OnClick(func() {
						app.closeUsageQuotasDrawer()
					})
				})
			})
		renderSettingsRule()

		// Active Filter Context Strip (only when harness or host filter is active)
		ui.Dynamic(func() {
			app.usageRev.Get()
			app.settingsRev.Get()
			app.shellRev.Get()
			app.themeRev.Get()
			filterLabel := app.usageActiveFilterLabel()
			if filterLabel == "" {
				return
			}
			curSpec := app.currentTheme()
			m := app.msgs()
			ui.Column().Key("usage-quotas-filter-strip").
				Style(s.Width(s.Fill), s.NoShrink(true)).
				Children(func() {
					ui.Row().Style(
						s.Width(s.Fill),
						s.Padding(Space2, Space4),
						s.Align(s.Center),
						s.Gap(Space2),
						s.Background(curSpec.Tokens.InsetFrameBg),
					).Children(func() {
						ui.Text(m.UsageQuotasFilterActive(filterLabel)).Style(
							s.FontSize(11),
							s.FontWeight(500),
							s.SingleLine(true),
							s.Grow(1),
							s.MinWidth(0),
							s.TextColor(s.Palette.TextMuted),
						).TruncateMiddle()
						showAllBtn := ui.ButtonBase().Key("btn-usage-quotas-show-all").
							Label(m.UsageQuotasShowAllBtn()).
							KeepFocus().
							Style(
								s.NoShrink(true),
								s.Padding(2, 8),
								s.Radius(RadiusMD),
								s.Background(curSpec.Transparent),
								s.Cursor(s.CursorPointer),
								s.Hover(s.Background(s.Palette.SurfaceHover)),
								s.Pressed(s.Background(s.Palette.SurfacePressed)),
								transitionInteractiveColors().attr(),
							)
						showAllBtn.Children(func() {
							ui.Text(m.UsageQuotasShowAllBtn()).Style(
								s.FontSize(11),
								s.FontWeight(600),
								s.SingleLine(true),
								s.TextColor(s.Palette.Accent),
							)
						})
						showAllBtn.OnClick(func() {
							app.clearUsageFilters()
						})
					})
					renderSettingsRule()
				})
		})

		// Scrollable Drawer Body
		ui.ScrollView().Key("usage-quotas-drawer-scroll").
			Style(s.Grow(1), s.Width(s.Fill)).
			Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Padding(Space4), s.Gap(Space3)).Children(func() {
					ui.Dynamic(func() {
						app.usageRev.Get()
						app.themeRev.Get()
						app.settingsRev.Get()
						app.shellRev.Get()

						spec := app.currentTheme()
						m := app.msgs()
						quotas := app.usageQuotas
						curCtx := ui.Current()
						animate := app.shouldAnimateThinkingIn(curCtx)
						reduceMotion := curCtx != nil && curCtx.Preferences().ReduceMotion

						if app.usageQuotasErr != "" {
							ui.Row().Key("usage-quotas-error-banner").
								Role(ui.RoleAlert).
								Style(
									s.Width(s.Fill),
									s.Padding(SpaceTight, Space3),
									s.Gap(Space2),
									s.Align(s.Center),
									s.Radius(RadiusLG),
									s.BorderWidth(1),
									s.Background(spec.BadgeDeletion.Alpha(0.12)),
									s.BorderColor(spec.BadgeDeletion.Alpha(0.55)),
									transitionInlineBanner().attr(),
								).
								Children(func() {
									ui.Text(m.UsageQuotasErrorPrefix(app.usageQuotasErr)).Style(
										s.FontSize(12),
										s.TextColor(spec.Tokens.StatusFailed),
										s.Grow(1),
										s.MinWidth(0),
									)
								})
						}

						if quotas == nil && app.usageQuotasLoading {
							ui.Row().Key("usage-quotas-loading-card").
								Role(ui.RoleStatus).
								Style(
									s.Width(s.Fill),
									s.Padding(Space3, Space4),
									s.Gap(Space2),
									s.Align(s.Center),
									s.Radius(RadiusXL),
									s.Background(s.Palette.Surface),
									s.BorderWidth(1),
									s.BorderColor(spec.Tokens.HairlineBorder),
								).
								Children(func() {
									renderInlineSpinnerBox(
										"usage-quotas-initial-spinner",
										14,
										s.Palette.Accent,
										s.Palette.TextMuted,
										"",
										animate,
										reduceMotion,
									)
									ui.Text(m.UsageQuotasLoading()).Style(
										s.FontSize(12),
										s.TextColor(s.Palette.TextMuted),
									)
								})
							return
						}

						if quotas == nil {
							return
						}

						now := app.clockNow()
						if now.IsZero() {
							now = time.Now()
						}
						visible, unsupported := client.FilterUsageQuotaEntries(quotas.Entries, app.usageHarnessFilter)

						if len(visible) > 0 {
							type indexedQuotaEntry struct {
								entry   protocol.UsageQuotaEntry
								windows []protocol.UsageQuotaWindow
								idx     int
							}
							var activeEntries, railEntries, noticeEntries []indexedQuotaEntry
							for i, entry := range visible {
								windows := protocol.ApplyElapsedQuotaResets(entry.Windows, entry.FetchedAt, now)
								item := indexedQuotaEntry{entry: entry, windows: windows, idx: i}
								switch {
								case len(windows) == 0 && (entry.Status == protocol.QuotaStatusAuthRequired || entry.Status == protocol.QuotaStatusError):
									railEntries = append(railEntries, item)
								case len(windows) == 0 && (entry.Status == protocol.QuotaStatusUnsupported || entry.Status == protocol.QuotaStatusUnavailable):
									noticeEntries = append(noticeEntries, item)
								default:
									activeEntries = append(activeEntries, item)
								}
							}

							showHostBadge := len(app.hosts) > 1

							if len(activeEntries) > 0 {
								ui.Column().Key("usage-quotas-ledger").
									Style(
										s.Width(s.Fill),
										s.Radius(RadiusXL),
										s.Overflow(s.Clip),
										s.Background(s.Palette.Surface),
										s.BorderWidth(1),
										s.BorderColor(spec.Tokens.HairlineBorder),
									).
									Children(func() {
										for i, item := range activeEntries {
											if i > 0 {
												renderSettingsRule()
											}
											app.renderUsageQuotaLedgerEntry(spec, m, item.entry, item.windows, now, showHostBadge, animate, reduceMotion, item.idx)
										}
									})
							}

							if len(railEntries) > 0 {
								ui.Column().Key("usage-quotas-rail").
									Style(
										s.Width(s.Fill),
										s.Radius(RadiusXL),
										s.Overflow(s.Clip),
										s.Background(s.Palette.Surface),
										s.BorderWidth(1),
										s.BorderColor(spec.Tokens.HairlineBorder),
									).
									Children(func() {
										for i, item := range railEntries {
											if i > 0 {
												renderSettingsRule()
											}
											app.renderUsageQuotaRailRow(spec, m, item.entry, showHostBadge, item.idx)
										}
									})
							}

							for _, item := range noticeEntries {
								app.renderUsageQuotaNoticeCard(spec, m, item.entry, showHostBadge, item.idx)
							}
						} else if len(unsupported) == 0 && app.usageQuotasErr == "" {
							ui.Row().Key("usage-quotas-empty").
								Style(
									s.Width(s.Fill),
									s.Padding(Space3, Space4),
									s.Radius(RadiusXL),
									s.Background(s.Palette.Surface),
									s.BorderWidth(1),
									s.BorderColor(spec.Tokens.HairlineBorder),
								).
								Children(func() {
									ui.Text(m.UsageQuotasEmpty()).Style(
										s.FontSize(12),
										s.TextColor(s.Palette.TextMuted),
									)
								})
						}

						if len(unsupported) > 0 {
							names := make([]string, 0, len(unsupported))
							for _, hk := range unsupported {
								names = append(names, app.quotaHarnessLabel(hk))
							}
							sep := ", "
							if strings.HasPrefix(strings.ToLower(app.effectiveLocale()), "zh") {
								sep = "、"
							}
							ui.Text(m.UsageQuotasUnsupportedFootnote(strings.Join(names, sep))).
								Key("usage-quotas-unsupported-footnote").
								Style(
									s.FontSize(11),
									s.TextColor(s.Palette.TextMuted),
									s.Padding(0, Space1),
								)
						}
					})
				})
			})
	})
}

func quotaEntryMeta(entry protocol.UsageQuotaEntry, idx int) (protocol.BrandID, string, string) {
	brand := entry.Brand
	if brand == "" && entry.Harness != "" {
		brand = protocol.ResolveHarnessBrand(entry.Harness)
	}
	displayName := strings.TrimSpace(entry.DisplayName)
	if displayName == "" {
		displayName = quotaHarnessDisplayName(entry.Harness)
	}
	cardKey := fmt.Sprintf("usage-quota-card-%d", idx)
	if id := strings.TrimSpace(entry.ID); id != "" {
		cardKey = "usage-quota-card-" + id
	}
	return brand, displayName, cardKey
}

func (app *App) renderUsageQuotaLedgerEntry(
	spec ThemeSpec,
	m locales.Messages,
	entry protocol.UsageQuotaEntry,
	windows []protocol.UsageQuotaWindow,
	now time.Time,
	showHostBadge bool,
	animate bool,
	reduceMotion bool,
	idx int,
) {
	brand, displayName, cardKey := quotaEntryMeta(entry, idx)

	ui.Column().Key(cardKey).
		Style(
			s.Width(s.Fill),
			s.Padding(Space3, Space4),
			s.Gap(SpaceSnug),
		).
		Children(func() {
			// Engine Header Row
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(Space2)).Children(func() {
				ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Align(s.Center), s.Gap(SpaceTight)).Children(func() {
					renderHarnessBrandBadge(brand, displayName, entry.Harness, 16)
					ui.Text(displayName).Style(
						s.FontSize(13),
						s.FontWeight(600),
						s.SingleLine(true),
						s.MinWidth(0),
						s.TextColor(s.Palette.Text),
					).TruncateMiddle().Tooltip(displayName)
					if plan := strings.TrimSpace(entry.Plan); plan != "" {
						ui.Text(plan).Style(
							s.FontSize(10),
							s.FontWeight(500),
							s.SingleLine(true),
							s.NoShrink(true),
							s.TextColor(s.Palette.TextMuted),
							s.Background(spec.Tokens.SliderTrackBg),
							s.Padding(1, 6),
							s.Radius(RadiusPill),
						)
					}
					if showHostBadge {
						if hName := strings.TrimSpace(entry.HostName); hName != "" {
							ui.Text(hName).Style(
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
					}
					if acct := strings.TrimSpace(entry.AccountLabel); acct != "" {
						ui.Text("·").Style(
							s.FontSize(11),
							s.SingleLine(true),
							s.NoShrink(true),
							s.TextColor(s.Palette.TextMuted),
						).AccessHidden(true)
						ui.Text(acct).Style(
							s.FontSize(11),
							s.SingleLine(true),
							s.MinWidth(0),
							s.TextColor(s.Palette.TextMuted),
						).TruncateMiddle().Tooltip(acct)
					}
				})

				// Right-aligned single freshness / status signal
				ui.Row().Style(s.NoShrink(true), s.Align(s.Center), s.Gap(Space1)).Children(func() {
					switch {
					case entry.Refreshing:
						renderInlineSpinnerBox(
							cardKey+"-spinner",
							12,
							s.Palette.Accent,
							s.Palette.TextMuted,
							"",
							animate,
							reduceMotion,
						)
					case entry.Stale || entry.Status == protocol.QuotaStatusStale:
						label := m.UsageQuotasStatusCached()
						if entry.FetchedAt != nil && !entry.FetchedAt.IsZero() {
							if age := formatQuotaRelativeAge(*entry.FetchedAt, now, m); age != "" {
								label = m.UsageQuotasStatusCachedWithAge(age)
							}
						}
						ui.Text(label).Style(
							s.FontSize(11),
							s.FontWeight(500),
							s.FontFeatures("tnum"),
							s.SingleLine(true),
							s.TextColor(spec.Tokens.StatusApproval),
						)
					case entry.Source == protocol.QuotaSourceCodexLive &&
						entry.Status == protocol.QuotaStatusReady &&
						entry.FetchedAt != nil &&
						!entry.FetchedAt.IsZero() &&
						now.Sub(*entry.FetchedAt) < 60*time.Second:
						ui.Box().Style(
							s.Width(6),
							s.Height(6),
							s.Radius(RadiusPill),
							s.Background(spec.Tokens.StatusDone),
							s.NoShrink(true),
						).AccessHidden(true)
						ui.Text(m.UsageQuotasStatusLive()).Style(
							s.FontSize(11),
							s.FontWeight(600),
							s.SingleLine(true),
							s.TextColor(spec.Tokens.StatusDone),
						)
					case entry.FetchedAt != nil && !entry.FetchedAt.IsZero():
						if age := formatQuotaRelativeAge(*entry.FetchedAt, now, m); age != "" {
							ui.Text(age).Style(
								s.FontSize(11),
								s.FontFeatures("tnum"),
								s.SingleLine(true),
								s.TextColor(s.Palette.TextMuted),
							)
						}
					}
				})
			})

			// Optional stale cached reading warning strip
			if readErr := strings.TrimSpace(entry.ReadError); readErr != "" {
				ui.Row().Style(
					s.Width(s.Fill),
					s.Padding(Space1, Space2),
					s.Radius(RadiusMD),
					s.BorderWidth(1),
					s.Background(spec.Tokens.StatusApproval.Alpha(0.14)),
					s.BorderColor(spec.Tokens.StatusApproval.Alpha(0.45)),
				).Children(func() {
					ui.Text(m.UsageQuotasStaleWarning(readErr)).Style(
						s.FontSize(11),
						s.TextColor(spec.Tokens.StatusApproval),
						s.Grow(1),
						s.MinWidth(0),
					)
				})
			}

			// Entry Body: loading, empty fallback, or explicit 2-column window/group grid
			switch {
			case entry.Status == protocol.QuotaStatusLoading && len(windows) == 0:
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(Space2)).Children(func() {
					renderInlineSpinnerBox(
						cardKey+"-body-spinner",
						13,
						s.Palette.Accent,
						s.Palette.TextMuted,
						"",
						animate,
						reduceMotion,
					)
					ui.Text(m.UsageQuotasEntryLoading()).Style(
						s.FontSize(12),
						s.TextColor(s.Palette.TextMuted),
					)
				})

			case len(windows) == 0:
				ui.Text(m.UsageQuotasNoWindows()).Style(
					s.FontSize(12),
					s.TextColor(s.Palette.TextMuted),
				)

			default:
				groups := groupUsageQuotaWindows(windows)
				loc := app.effectiveLocale()
				hasNamedGroups := false
				for _, grp := range groups {
					if grp.name != "" {
						hasNamedGroups = true
						break
					}
				}

				if hasNamedGroups {
					ui.Column().Style(s.Width(s.Fill), s.Gap(Space3)).Children(func() {
						for gi, grp := range groups {
							ui.Column().Key(fmt.Sprintf("%s-grp-%d", cardKey, gi)).
								Style(s.Width(s.Fill), s.Gap(Space2)).
								Children(func() {
									if grp.name != "" {
										hdr := ui.Text(localizeQuotaGroupName(m, grp.name)).Style(
											s.FontSize(11),
											s.FontWeight(600),
											s.SingleLine(true),
											s.MinWidth(0),
											s.TextColor(s.Palette.TextMuted),
										).TruncateMiddle()
										if grp.description != "" {
											hdr.Tooltip(grp.description)
										}
									}
									renderUsageQuotaWindowGrid(spec, m, grp.windows, now, loc, fmt.Sprintf("%s-g%d", cardKey, gi))
								})
						}
					})
				} else {
					renderUsageQuotaWindowGrid(spec, m, windows, now, loc, cardKey)
				}
			}

			// Footer credits chips (neutral pills)
			hasCredits := entry.CreditsUnlimited || strings.TrimSpace(entry.CreditsBalance) != ""
			hasResetCredits := entry.ResetCreditsAvail > 0
			if hasCredits || hasResetCredits {
				ui.Row().Style(
					s.Width(s.Fill),
					s.Align(s.Center),
					s.Gap(SpaceTight),
					s.Wrap(true),
					s.Padding(SpaceHair, 0, 0, 0),
				).Children(func() {
					chipStyle := s.Of(
						s.FontSize(10),
						s.FontWeight(500),
						s.FontFeatures("tnum"),
						s.SingleLine(true),
						s.TextColor(s.Palette.TextMuted),
						s.Background(spec.Tokens.SliderTrackBg),
						s.Padding(2, 7),
						s.Radius(RadiusPill),
					)
					if entry.CreditsUnlimited {
						ui.Text(m.UsageQuotasCreditsUnlimited()).Style(chipStyle)
					} else if bal := strings.TrimSpace(entry.CreditsBalance); bal != "" {
						ui.Text(m.UsageQuotasCreditsBalance(bal)).Style(chipStyle)
					}
					if hasResetCredits {
						ui.Text(m.UsageQuotasResetCreditsAvail(int(entry.ResetCreditsAvail))).Style(chipStyle)
					}
				})
			}
		})
}

func (app *App) renderUsageQuotaRailRow(
	spec ThemeSpec,
	m locales.Messages,
	entry protocol.UsageQuotaEntry,
	showHostBadge bool,
	idx int,
) {
	brand, displayName, cardKey := quotaEntryMeta(entry, idx)

	ui.Row().Key(cardKey).
		Style(
			s.Width(s.Fill),
			s.Padding(SpaceTight, Space4),
			s.Align(s.Center),
			s.Gap(Space2),
		).
		Children(func() {
			ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Align(s.Center), s.Gap(SpaceTight)).Children(func() {
				renderHarnessBrandBadge(brand, displayName, entry.Harness, 14).Style(s.Opacity(0.75))
				ui.Text(displayName).Style(
					s.FontSize(12),
					s.FontWeight(500),
					s.SingleLine(true),
					s.MinWidth(0),
					s.TextColor(s.Palette.Text),
				).TruncateMiddle().Tooltip(displayName)
				ui.Text("·").Style(
					s.FontSize(11),
					s.SingleLine(true),
					s.NoShrink(true),
					s.TextColor(s.Palette.TextMuted),
				).AccessHidden(true)
				if entry.Status == protocol.QuotaStatusError {
					errText := ui.Text(m.UsageQuotasStatusFailed()).Style(
						s.FontSize(11),
						s.FontWeight(500),
						s.SingleLine(true),
						s.NoShrink(true),
						s.TextColor(spec.Tokens.StatusFailed),
					)
					if rawErr := strings.TrimSpace(entry.Error); rawErr != "" {
						errText.Tooltip(rawErr)
					}
				} else {
					ui.Text(m.UsageQuotasStatusNotSignedIn()).Style(
						s.FontSize(11),
						s.SingleLine(true),
						s.NoShrink(true),
						s.TextColor(s.Palette.TextMuted),
					)
				}
				if showHostBadge {
					if hName := strings.TrimSpace(entry.HostName); hName != "" {
						ui.Text(hName).Style(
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
				}
			})

			if entry.Status == protocol.QuotaStatusError {
				retryBtn := ui.ButtonBase().Key("btn-quota-retry-" + cardKey).
					Label(m.UsageQuotasRetryBtn()).
					Tooltip(m.UsageQuotasRefreshLabel()).
					KeepFocus().
					Disabled(func() bool {
						app.usageRev.Get()
						app.shellRev.Get()
						app.overlayRev.Get()
						return app.isUsageQuotasBusy() || app.isUsageRefreshLocked()
					}).
					Style(
						s.NoShrink(true),
						s.Align(s.Center),
						s.Justify(s.Center),
						s.Padding(3, 8),
						s.Radius(RadiusMD),
						s.Background(spec.Transparent),
						s.Cursor(s.CursorPointer),
						s.When(func() bool {
							app.usageRev.Get()
							app.shellRev.Get()
							app.overlayRev.Get()
							return app.isUsageQuotasBusy() || app.isUsageRefreshLocked()
						}, s.Cursor(s.CursorDefault), s.Opacity(0.45)),
						s.Hover(s.Background(s.Palette.SurfaceHover)),
						s.Pressed(s.Background(s.Palette.SurfacePressed)),
						transitionInteractiveColors().attr(),
					)
				retryBtn.Children(func() {
					ui.Text(m.UsageQuotasRetryBtn()).Style(
						s.FontSize(11),
						s.FontWeight(500),
						s.SingleLine(true),
						s.TextColor(s.Palette.TextMuted),
					)
				})
				retryBtn.OnClick(func() {
					if !app.isUsageQuotasBusy() && !app.isUsageRefreshLocked() {
						app.refreshUsageQuotasAsyncWithOptions(true)
					}
				})
				return
			}

			if loginCmd := quotaAuthLoginCommand(entry.Harness); loginCmd != "" {
				copyLabel := m.UsageQuotasCopyCommandLabel(loginCmd)
				copyBtn := ui.ButtonBase().Key("btn-quota-copy-" + cardKey).
					Group().
					Label(copyLabel).
					Tooltip(copyLabel).
					KeepFocus().
					Style(
						s.NoShrink(true),
						s.Align(s.Center),
						s.Gap(SpaceTight),
						s.Padding(3, 8),
						s.Radius(RadiusMD),
						s.BorderWidth(1),
						s.BorderColor(spec.Tokens.HairlineBorder),
						s.Background(spec.Tokens.InsetFrameBg),
						s.Cursor(s.CursorPointer),
						s.Hover(s.Background(s.Palette.SurfaceHover)),
						s.Pressed(s.Background(s.Palette.SurfacePressed)),
						transitionInteractiveColors().attr(),
					)
				copyBtn.Children(func() {
					ui.Text(loginCmd).Style(
						s.Font("monospace"),
						s.FontSize(11),
						s.SingleLine(true),
						s.TextColor(s.Palette.Text),
					)
					ui.Box().
						Style(s.Width(11), s.Height(11), s.NoShrink(true)).
						AccessHidden(true).
						Draw(func(p *ui.Painter, r ui.Rect) {
							drawQuotaCopyGlyph(p, r, spec.UI.TextMuted)
						})
				})
				copyBtn.OnClick(func() {
					app.writeClipboardText(loginCmd)
					app.showToastSuccess(app.msgs().UsageQuotasCopiedCmdToast(loginCmd))
				})
			}
		})
}

func (app *App) renderUsageQuotaNoticeCard(
	spec ThemeSpec,
	m locales.Messages,
	entry protocol.UsageQuotaEntry,
	showHostBadge bool,
	idx int,
) {
	brand, displayName, cardKey := quotaEntryMeta(entry, idx)

	var bodyMsg string
	if entry.Status == protocol.QuotaStatusUnsupported {
		switch entry.Harness {
		case protocol.HarnessDroid:
			bodyMsg = m.UsageQuotasUnsupportedDroid()
		case protocol.HarnessOpenCode:
			bodyMsg = m.UsageQuotasUnsupportedOpenCode()
		default:
			bodyMsg = m.UsageQuotasUnsupportedGeneric()
		}
	} else {
		bodyMsg = m.UsageQuotasUnavailableDesc(displayName)
	}

	ui.Column().Key(cardKey).
		Style(
			s.Width(s.Fill),
			s.Radius(RadiusXL),
			s.Background(s.Palette.Surface),
			s.BorderWidth(1),
			s.BorderColor(spec.Tokens.HairlineBorder),
			s.Padding(Space3, Space4),
			s.Gap(SpaceTight),
		).
		Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(SpaceTight)).Children(func() {
				renderHarnessBrandBadge(brand, displayName, entry.Harness, 16)
				ui.Text(displayName).Style(
					s.FontSize(13),
					s.FontWeight(600),
					s.SingleLine(true),
					s.MinWidth(0),
					s.TextColor(s.Palette.Text),
				).TruncateMiddle().Tooltip(displayName)
				if showHostBadge {
					if hName := strings.TrimSpace(entry.HostName); hName != "" {
						ui.Text(hName).Style(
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
				}
			})
			ui.Text(bodyMsg).Style(
				s.FontSize(12),
				s.TextColor(s.Palette.TextMuted),
			)
		})
}

// drawQuotaGaugeGlyph paints a crisp 14x14 open-arc gauge icon (270° arc + needle)
// using the active theme's ink token without adding an unregistered SVG asset.
func drawQuotaGaugeGlyph(p *ui.Painter, r ui.Rect, col s.Color) {
	if r.W < 6 || r.H < 6 {
		return
	}
	resolved := resolvePainterColor(p, col)
	if resolved.A == 0 {
		return
	}
	dim := min(r.W, r.H)
	cx := r.X + r.W*0.5
	cy := r.Y + r.H*0.54
	sw := max(float32(1.15), min(float32(1.45), dim*0.095))
	rad := dim*0.40 - sw*0.25
	if rad <= 2 {
		return
	}

	const (
		startAngle = 3.0 * math.Pi / 4.0 // 135° (bottom-left)
		sweepAngle = 1.5 * math.Pi       // 270° clockwise around top to 45° (bottom-right)
		segs       = 20
	)
	var arc [segs][2]float32
	for i := 0; i < segs; i++ {
		a := startAngle + sweepAngle*float64(i)/float64(segs-1)
		arc[i] = [2]float32{
			cx + rad*float32(math.Cos(a)),
			cy + rad*float32(math.Sin(a)),
		}
	}
	p.StrokePolyline(arc[:], sw, resolved)
	for _, end := range [2][2]float32{arc[0], arc[segs-1]} {
		p.Fill(ui.Rect{X: end[0] - sw*0.5, Y: end[1] - sw*0.5, W: sw, H: sw}, resolved, sw*0.5)
	}

	// Needle pointing up-right (~1:30 o'clock) + center pivot dot.
	needleAngle := -math.Pi / 4.0
	needleLen := rad * 0.68
	nx := cx + needleLen*float32(math.Cos(needleAngle))
	ny := cy + needleLen*float32(math.Sin(needleAngle))
	p.Line(cx, cy, nx, ny, sw, resolved)
	p.Fill(ui.Rect{X: nx - sw*0.5, Y: ny - sw*0.5, W: sw, H: sw}, resolved, sw*0.5)

	pivotD := max(float32(2.0), sw*1.6)
	p.Fill(ui.Rect{X: cx - pivotD*0.5, Y: cy - pivotD*0.5, W: pivotD, H: pivotD}, resolved, pivotD*0.5)
}

func renderUsageQuotaWindowGrid(
	spec ThemeSpec,
	m locales.Messages,
	windows []protocol.UsageQuotaWindow,
	now time.Time,
	locale string,
	keyPrefix string,
) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(Space3)).Children(func() {
		for i := 0; i < len(windows); i += 2 {
			ui.Row().Key(fmt.Sprintf("%s-wrow-%d", keyPrefix, i/2)).
				Style(s.Width(s.Fill), s.Align(s.Start), s.Gap(20)).
				Children(func() {
					ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
						renderUsageQuotaWindowRow(spec, m, windows[i], now, locale, fmt.Sprintf("%s-w%d", keyPrefix, i))
					})
					if i+1 < len(windows) {
						ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
							renderUsageQuotaWindowRow(spec, m, windows[i+1], now, locale, fmt.Sprintf("%s-w%d", keyPrefix, i+1))
						})
					} else {
						ui.Box().Style(s.Grow(1), s.MinWidth(0)).AccessHidden(true)
					}
				})
		}
	})
}

// drawQuotaCopyGlyph paints a crisp 11x11 overlapping-squares copy glyph using
// the active theme's muted ink without adding an unregistered SVG asset.
func drawQuotaCopyGlyph(p *ui.Painter, r ui.Rect, col s.Color) {
	if r.W < 6 || r.H < 6 {
		return
	}
	resolved := resolvePainterColor(p, col)
	if resolved.A == 0 {
		return
	}
	x0, y0 := r.X, r.Y
	w, h := r.W, r.H

	var back ui.Path
	back.MoveTo(x0+w*0.20, y0+h*0.66).
		LineTo(x0+w*0.10, y0+h*0.66).
		LineTo(x0+w*0.10, y0+h*0.10).
		LineTo(x0+w*0.66, y0+h*0.10).
		LineTo(x0+w*0.66, y0+h*0.20)
	p.StrokePath(&back, 1.1, resolved)

	fx, fy := x0+w*0.34, y0+h*0.34
	fw, fh := w*0.56, h*0.56
	var front ui.Path
	front.MoveTo(fx, fy).
		LineTo(fx+fw, fy).
		LineTo(fx+fw, fy+fh).
		LineTo(fx, fy+fh).
		Close()
	p.StrokePath(&front, 1.1, resolved)
}

func localizeQuotaGroupName(m locales.Messages, raw string) string {
	trimmed := strings.TrimSpace(raw)
	switch strings.ToLower(trimmed) {
	case "gemini models":
		return m.UsageQuotasGroupGemini()
	case "claude and gpt models", "claude & gpt models":
		return m.UsageQuotasGroupClaudeGPT()
	case "standard":
		return m.UsageQuotasGroupStandard()
	case "droid core":
		return m.UsageQuotasGroupDroidCore()
	default:
		return trimmed
	}
}

func shouldRenderQuotaProgressBar(w protocol.UsageQuotaWindow, isResetPending bool) bool {
	return w.HasPercent && !isResetPending && !w.Unlimited
}

type quotaWindowGroup struct {
	name        string
	description string
	windows     []protocol.UsageQuotaWindow
}

func groupUsageQuotaWindows(windows []protocol.UsageQuotaWindow) []quotaWindowGroup {
	if len(windows) == 0 {
		return nil
	}
	var groups []quotaWindowGroup
	idxByName := make(map[string]int, len(windows))
	for _, w := range windows {
		gName := strings.TrimSpace(w.Group)
		if idx, ok := idxByName[gName]; ok {
			groups[idx].windows = append(groups[idx].windows, w)
			if groups[idx].description == "" && strings.TrimSpace(w.GroupDescription) != "" {
				groups[idx].description = strings.TrimSpace(w.GroupDescription)
			}
			continue
		}
		idxByName[gName] = len(groups)
		groups = append(groups, quotaWindowGroup{
			name:        gName,
			description: strings.TrimSpace(w.GroupDescription),
			windows:     []protocol.UsageQuotaWindow{w},
		})
	}
	return groups
}

func renderUsageQuotaWindowRow(
	spec ThemeSpec,
	m locales.Messages,
	w protocol.UsageQuotaWindow,
	now time.Time,
	locale string,
	key string,
) {
	isResetPending := w.Status == protocol.QuotaWindowResetPending ||
		(w.NotReadSince != nil && !w.NotReadSince.IsZero())

	status := w.Status
	if isResetPending {
		status = protocol.QuotaWindowResetPending
	} else if status == "" {
		if w.Unlimited {
			status = protocol.QuotaWindowOK
		} else {
			status = protocol.ComputeQuotaWindowStatus(w.UsedPercent, w.HasPercent, w.NotReadSince)
		}
	}
	if w.HasPercent && !isResetPending && !w.Unlimited && protocol.ClampPercent(w.RemainingPercent) <= 0 {
		status = protocol.QuotaWindowExhausted
	}

	label := formatUsageQuotaWindowLabel(m, w)
	isZh := strings.HasPrefix(strings.ToLower(locale), "zh")

	ui.Column().Key(key).Style(s.Width(s.Fill), s.Gap(Space1)).Children(func() {
		// Top line: muted window label on left, focal value on right
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Baseline), s.Gap(Space2)).Children(func() {
			ui.Text(label).Style(
				s.FontSize(12),
				s.FontWeight(500),
				s.SingleLine(true),
				s.MinWidth(0),
				s.TextColor(s.Palette.TextMuted),
			).TruncateMiddle()
			ui.Spacer()
			switch {
			case isResetPending:
				ui.Text(m.UsageQuotasResetPending()).Style(
					s.FontSize(11),
					s.FontWeight(600),
					s.SingleLine(true),
					s.NoShrink(true),
					s.TextColor(spec.Tokens.StatusApproval),
				)
			case w.Unlimited:
				ui.Text(m.UsageQuotasUnlimited()).Style(
					s.FontSize(12),
					s.FontWeight(600),
					s.SingleLine(true),
					s.NoShrink(true),
					s.TextColor(spec.Tokens.StatusDone),
				)
			case w.HasPercent && status == protocol.QuotaWindowExhausted:
				ui.Text(m.UsageQuotasExhausted()).Style(
					s.FontSize(12.5),
					s.FontWeight(600),
					s.SingleLine(true),
					s.NoShrink(true),
					s.TextColor(spec.Tokens.StatusFailed),
				)
			case w.HasPercent:
				numCol := s.Palette.Text
				if status == protocol.QuotaWindowWarning {
					numCol = spec.Tokens.StatusApproval
				}
				pctStr := formatQuotaPercentValue(w.RemainingPercent)
				ui.Row().
					Role(ui.RoleGroup).
					Label(m.UsageQuotasRemainingPercent(pctStr)).
					Style(s.Align(s.Baseline), s.Gap(Space1), s.NoShrink(true)).
					Children(func() {
						if disp := strings.TrimSpace(w.DisplayText); disp != "" {
							ui.Text(disp).Style(
								s.FontSize(11),
								s.FontFeatures("tnum"),
								s.SingleLine(true),
								s.TextColor(s.Palette.TextMuted),
							)
						}
						if isZh {
							ui.Text(m.UsageQuotasUnitLeft()).Style(
								s.FontSize(10.5),
								s.FontWeight(400),
								s.SingleLine(true),
								s.TextColor(s.Palette.TextMuted),
							)
							ui.Text(pctStr + "%").Style(
								s.FontSize(13.5),
								s.FontWeight(600),
								s.FontFeatures("tnum"),
								s.SingleLine(true),
								s.TextColor(numCol),
							)
						} else {
							ui.Text(pctStr + "%").Style(
								s.FontSize(13.5),
								s.FontWeight(600),
								s.FontFeatures("tnum"),
								s.SingleLine(true),
								s.TextColor(numCol),
							)
							ui.Text(m.UsageQuotasUnitLeft()).Style(
								s.FontSize(10.5),
								s.FontWeight(400),
								s.SingleLine(true),
								s.TextColor(s.Palette.TextMuted),
							)
						}
					})
			case strings.TrimSpace(w.DisplayText) != "":
				ui.Text(strings.TrimSpace(w.DisplayText)).Style(
					s.FontSize(12),
					s.FontWeight(600),
					s.FontFeatures("tnum"),
					s.SingleLine(true),
					s.NoShrink(true),
					s.TextColor(s.Palette.Text),
				)
			default:
				ui.Text("—").Style(
					s.FontSize(12),
					s.SingleLine(true),
					s.NoShrink(true),
					s.TextColor(s.Palette.TextMuted),
				)
			}
		})

		// Honest 4px progress bar ONLY for real numeric percentage windows
		if shouldRenderQuotaProgressBar(w, isResetPending) {
			var fillPct float32
			var fillCol s.Color
			switch status {
			case protocol.QuotaWindowExhausted:
				fillPct = 0
				fillCol = spec.Tokens.StatusFailed
			case protocol.QuotaWindowWarning:
				fillPct = float32(protocol.ClampPercent(w.RemainingPercent))
				fillCol = spec.Tokens.StatusApproval
			default:
				fillPct = float32(protocol.ClampPercent(w.RemainingPercent))
				fillCol = spec.Tokens.StatusDone
			}
			renderUsageQuotaProgressBar(key+"-bar", fillPct, fillCol, spec.Tokens.SliderTrackBg)
		}

		// Line 3: reset countdown ONLY (never leak raw English window.Note into body text)
		if !isResetPending && w.ResetsAt != nil && !w.ResetsAt.IsZero() {
			if countdown := client.FormatQuotaResetCountdown(*w.ResetsAt, now, locale); countdown != "" {
				ui.Text(m.UsageQuotasResetsIn(countdown)).Style(
					s.FontSize(11),
					s.FontFeatures("tnum"),
					s.SingleLine(true),
					s.TextColor(s.Palette.TextMuted),
				)
			}
		}
	})
}

func renderUsageQuotaProgressBar(key string, fillPct float32, fillCol, trackCol s.Color) {
	pct := fillPct
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	if pct > 0 && pct < 2 {
		pct = 2
	}
	ui.Row().Key(key).Style(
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

func formatUsageQuotaWindowLabel(m locales.Messages, w protocol.UsageQuotaWindow) string {
	raw := strings.TrimSpace(w.Label)
	lower := strings.ToLower(raw)
	switch {
	case w.WindowKind == protocol.QuotaWindowKind5H && (raw == "" || lower == "5h" || lower == "5-hour" || lower == "5 hour"):
		return m.UsageQuotasWindow5h()
	case lower == "7d" || lower == "7-day" || lower == "7 day":
		return m.UsageQuotasWindow7d()
	case w.WindowKind == protocol.QuotaWindowKindWeekly && (raw == "" || lower == "weekly" || lower == "week"):
		return m.UsageQuotasWindowWeekly()
	case w.WindowKind == protocol.QuotaWindowKindMonthly && (raw == "" || lower == "monthly" || lower == "month" || lower == "30d"):
		return m.UsageQuotasWindowMonthly()
	case w.WindowKind == protocol.QuotaWindowKindSpend && (raw == "" || lower == "spend" || lower == "spending" || lower == "spending limit" || lower == "monthly spend"):
		return m.UsageQuotasWindowSpend()
	case raw != "":
		return raw
	default:
		return m.UsageQuotasWindowGeneric()
	}
}

func formatQuotaPercentValue(pct float64) string {
	clamped := protocol.ClampPercent(pct)
	rounded := math.Round(clamped)
	if math.Abs(clamped-rounded) < 0.05 {
		return fmt.Sprintf("%.0f", rounded)
	}
	return fmt.Sprintf("%.1f", clamped)
}

func formatQuotaRelativeAge(fetchedAt, now time.Time, m locales.Messages) string {
	if fetchedAt.IsZero() {
		return ""
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	d := now.UTC().Sub(fetchedAt.UTC())
	if d < time.Minute {
		return m.UsageQuotasAgeJustNow()
	}
	if d < time.Hour {
		return m.UsageQuotasAgeMinutes(int(d / time.Minute))
	}
	if d < 24*time.Hour {
		return m.UsageQuotasAgeHours(int(d / time.Hour))
	}
	return m.UsageQuotasAgeDays(int(d / (24 * time.Hour)))
}

type usageHarnessFilterOption struct {
	kind  protocol.HarnessKind
	key   string
	label string
	brand protocol.BrandID
	order int
}

// usageHarnessFilterOptions dynamically assembles the Usage view's harness filter
// tabs from canonical protocol descriptors, live host-reported harnesses, and
// any harnesses present in the current usage summary or quota entries.
func (app *App) usageHarnessFilterOptions() []usageHarnessFilterOption {
	m := app.msgs()
	byKind := make(map[protocol.HarnessKind]usageHarnessFilterOption)

	addKind := func(raw protocol.HarnessKind, label string, brand protocol.BrandID, order int) {
		kind := protocol.NormalizeHarnessKind(string(raw))
		if kind == "" || kind == protocol.HarnessPTY {
			return
		}
		cur, exists := byKind[kind]
		if !exists {
			cur = usageHarnessFilterOption{
				kind:  kind,
				key:   string(kind),
				label: protocol.HarnessShortLabel(kind),
				brand: protocol.ResolveHarnessBrand(kind),
				order: protocol.HarnessOrder(kind),
			}
		}
		if s := strings.TrimSpace(label); s != "" {
			cur.label = s
		}
		if cur.label == "" {
			cur.label = string(kind)
		}
		if brand != "" {
			cur.brand = brand
		}
		if order > 0 {
			cur.order = order
		}
		byKind[kind] = cur
	}

	for _, desc := range protocol.StructuredHarnessDescriptors() {
		addKind(desc.Kind, desc.ShortLabel, desc.Brand, desc.Order)
	}
	for _, hs := range app.hosts {
		for _, hi := range hs.Harnesses {
			if !isStructuredHarnessInfo(hi) {
				continue
			}
			addKind(hi.Kind, harnessInfoShortLabel(hi), harnessInfoBrand(hi), hi.Order)
		}
	}
	for _, hs := range app.hostMap {
		for _, hi := range hs.Harnesses {
			if !isStructuredHarnessInfo(hi) {
				continue
			}
			addKind(hi.Kind, harnessInfoShortLabel(hi), harnessInfoBrand(hi), hi.Order)
		}
	}
	if app.usageSummary != nil {
		for _, item := range app.usageSummary.ByHarness {
			addKind(item.Harness, "", item.Brand, 0)
		}
		for _, item := range app.usageSummary.ByModel {
			addKind(item.Harness, "", "", 0)
		}
		for _, item := range app.usageSummary.RecentSessions {
			addKind(item.Harness, "", "", 0)
		}
	}
	if app.usageQuotas != nil {
		for _, entry := range app.usageQuotas.Entries {
			addKind(entry.Harness, "", entry.Brand, 0)
		}
	}
	if app.usageHarnessFilter != "" {
		addKind(app.usageHarnessFilter, "", "", 0)
	}

	items := make([]usageHarnessFilterOption, 0, len(byKind))
	for _, item := range byKind {
		items = append(items, item)
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].order != items[j].order {
			return items[i].order < items[j].order
		}
		return items[i].kind < items[j].kind
	})

	out := make([]usageHarnessFilterOption, 0, len(items)+1)
	out = append(out, usageHarnessFilterOption{
		kind:  "",
		key:   "all",
		label: m.UsageFilterAllHarnesses(),
	})
	out = append(out, items...)
	return out
}

func quotaAuthLoginCommand(kind protocol.HarnessKind) string {
	switch protocol.NormalizeHarnessKind(string(kind)) {
	case protocol.HarnessCodex:
		return "codex login"
	case protocol.HarnessAntigravity:
		return "agy login"
	case protocol.HarnessOMP:
		return "omp login"
	case protocol.HarnessDroid:
		return "droid"
	default:
		return ""
	}
}

func quotaHarnessDisplayName(kind protocol.HarnessKind) string {
	if s := protocol.HarnessShortLabel(kind); s != "" {
		return s
	}
	if s := protocol.HarnessQuotaDisplayName(kind); s != "" {
		return s
	}
	return strings.TrimSpace(string(kind))
}

func (app *App) quotaHarnessLabel(kind protocol.HarnessKind) string {
	if s := app.harnessShortLabel(app.usageHostFilter, kind); s != "" {
		return s
	}
	return quotaHarnessDisplayName(kind)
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
				app.renderSegmentedControl("usage-chart-metric", []segmentedOption{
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
									shortName := app.harnessShortLabel(app.usageHostFilter, item.Harness)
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
					brand = app.harnessBrand(app.usageHostFilter, item.Harness)
				}
				shortName := app.harnessShortLabel(app.usageHostFilter, item.Harness)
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
						renderHarnessBrandBadge(brand, shortName, item.Harness, 16)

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

func buildSampleUsageQuotas(now time.Time) protocol.UsageQuotasResult {
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	fetchedAt := now.Add(-2 * time.Minute)
	codex5h := now.Add(3*time.Hour + 42*time.Minute)
	codex7d := now.Add(4*24*time.Hour + 11*time.Hour)
	agy5h := now.Add(2*time.Hour + 18*time.Minute)
	agyWeekly := now.Add(5*24*time.Hour + 6*time.Hour)
	omp5h := now.Add(4*time.Hour + 5*time.Minute)
	ompWeekly := now.Add(3*24*time.Hour + 17*time.Hour)
	droid5h := now.Add(3*time.Hour + 15*time.Minute)
	droidWeekly := now.Add(4*24*time.Hour + 8*time.Hour)
	droidMonthly := now.Add(18*24*time.Hour + 4*time.Hour)

	return protocol.UsageQuotasResult{
		GeneratedAt: now,
		Entries: []protocol.UsageQuotaEntry{
			{
				ID:                "sample-codex",
				Harness:           protocol.HarnessCodex,
				DisplayName:       "Codex",
				Brand:             protocol.BrandCodex,
				Plan:              "Plus",
				AccountLabel:      "d***@example.com",
				Status:            protocol.QuotaStatusReady,
				Source:            protocol.QuotaSourceCodexRPC,
				FetchedAt:         &fetchedAt,
				CreditsBalance:    "120 credits",
				ResetCreditsAvail: 2,
				Windows: []protocol.UsageQuotaWindow{
					{
						ID:               "primary",
						Label:            "5h",
						WindowKind:       protocol.QuotaWindowKind5H,
						DurationMinutes:  300,
						UsedPercent:      18,
						RemainingPercent: 82,
						HasPercent:       true,
						ResetsAt:         &codex5h,
						Status:           protocol.QuotaWindowOK,
					},
					{
						ID:               "secondary",
						Label:            "7d",
						WindowKind:       protocol.QuotaWindowKindWeekly,
						DurationMinutes:  10080,
						UsedPercent:      36,
						RemainingPercent: 64,
						HasPercent:       true,
						ResetsAt:         &codex7d,
						Status:           protocol.QuotaWindowOK,
					},
				},
			},
			{
				ID:           "sample-agy",
				Harness:      protocol.HarnessAntigravity,
				DisplayName:  "Antigravity",
				Brand:        protocol.BrandAntigravity,
				Plan:         "Pro",
				AccountLabel: "d***@gmail.com",
				Status:       protocol.QuotaStatusReady,
				Source:       protocol.QuotaSourceAgyCLI,
				FetchedAt:    &fetchedAt,
				Windows: []protocol.UsageQuotaWindow{
					{
						ID:               "gemini-5h",
						Group:            "Gemini Models",
						Label:            "5h",
						WindowKind:       protocol.QuotaWindowKind5H,
						DurationMinutes:  300,
						UsedPercent:      12,
						RemainingPercent: 88,
						HasPercent:       true,
						ResetsAt:         &agy5h,
						Status:           protocol.QuotaWindowOK,
					},
					{
						ID:               "gemini-weekly",
						Group:            "Gemini Models",
						Label:            "Weekly",
						WindowKind:       protocol.QuotaWindowKindWeekly,
						DurationMinutes:  10080,
						UsedPercent:      25,
						RemainingPercent: 75,
						HasPercent:       true,
						ResetsAt:         &agyWeekly,
						Status:           protocol.QuotaWindowOK,
					},
					{
						ID:               "claude-gpt-5h",
						Group:            "Claude & GPT Models",
						Label:            "5h",
						WindowKind:       protocol.QuotaWindowKind5H,
						DurationMinutes:  300,
						UsedPercent:      84,
						RemainingPercent: 16,
						HasPercent:       true,
						ResetsAt:         &agy5h,
						Status:           protocol.QuotaWindowWarning,
					},
					{
						ID:               "claude-gpt-weekly",
						Group:            "Claude & GPT Models",
						Label:            "Weekly",
						WindowKind:       protocol.QuotaWindowKindWeekly,
						DurationMinutes:  10080,
						UsedPercent:      48,
						RemainingPercent: 52,
						HasPercent:       true,
						ResetsAt:         &agyWeekly,
						Status:           protocol.QuotaWindowOK,
					},
				},
			},
			{
				ID:           "sample-omp-anthropic",
				Harness:      protocol.HarnessOMP,
				Provider:     "anthropic",
				DisplayName:  "OMP · Anthropic",
				Brand:        protocol.BrandAnthropic,
				Plan:         "Max",
				AccountLabel: "d***@anthropic.local",
				Status:       protocol.QuotaStatusReady,
				Source:       protocol.QuotaSourceOMPCLI,
				FetchedAt:    &fetchedAt,
				Windows: []protocol.UsageQuotaWindow{
					{
						ID:               "omp-5h",
						Label:            "5h",
						WindowKind:       protocol.QuotaWindowKind5H,
						DurationMinutes:  300,
						UsedPercent:      24,
						RemainingPercent: 76,
						HasPercent:       true,
						ResetsAt:         &omp5h,
						Status:           protocol.QuotaWindowOK,
					},
					{
						ID:               "omp-weekly",
						Label:            "Weekly",
						WindowKind:       protocol.QuotaWindowKindWeekly,
						DurationMinutes:  10080,
						UsedPercent:      41,
						RemainingPercent: 59,
						HasPercent:       true,
						ResetsAt:         &ompWeekly,
						Status:           protocol.QuotaWindowOK,
					},
				},
			},
			{
				ID:           "sample-droid",
				Harness:      protocol.HarnessDroid,
				DisplayName:  "Droid",
				Brand:        protocol.BrandDroid,
				AccountLabel: "d***@factory.local",
				Status:       protocol.QuotaStatusReady,
				Source:       protocol.QuotaSourceDroidLimits,
				FetchedAt:    &fetchedAt,
				Windows: []protocol.UsageQuotaWindow{
					{
						ID:               "droid-standard-5h",
						Group:            "Standard",
						Label:            "5h",
						WindowKind:       protocol.QuotaWindowKind5H,
						DurationMinutes:  300,
						UsedPercent:      8,
						RemainingPercent: 92,
						HasPercent:       true,
						ResetsAt:         &droid5h,
						Status:           protocol.QuotaWindowOK,
					},
					{
						ID:               "droid-standard-weekly",
						Group:            "Standard",
						Label:            "Weekly",
						WindowKind:       protocol.QuotaWindowKindWeekly,
						DurationMinutes:  10080,
						UsedPercent:      16,
						RemainingPercent: 84,
						HasPercent:       true,
						ResetsAt:         &droidWeekly,
						Status:           protocol.QuotaWindowOK,
					},
					{
						ID:               "droid-standard-monthly",
						Group:            "Standard",
						Label:            "Monthly",
						WindowKind:       protocol.QuotaWindowKindMonthly,
						DurationMinutes:  43200,
						UsedPercent:      5,
						RemainingPercent: 95,
						HasPercent:       true,
						ResetsAt:         &droidMonthly,
						Status:           protocol.QuotaWindowOK,
					},
					{
						ID:               "droid-core-5h",
						Group:            "Droid Core",
						Label:            "5h",
						WindowKind:       protocol.QuotaWindowKind5H,
						DurationMinutes:  300,
						UsedPercent:      0,
						RemainingPercent: 100,
						HasPercent:       true,
						Status:           protocol.QuotaWindowOK,
					},
					{
						ID:               "droid-core-weekly",
						Group:            "Droid Core",
						Label:            "Weekly",
						WindowKind:       protocol.QuotaWindowKindWeekly,
						DurationMinutes:  10080,
						UsedPercent:      2,
						RemainingPercent: 98,
						HasPercent:       true,
						ResetsAt:         &droidWeekly,
						Status:           protocol.QuotaWindowOK,
					},
				},
			},
			{
				ID:          "sample-opencode",
				Harness:     protocol.HarnessOpenCode,
				DisplayName: "OpenCode",
				Brand:       protocol.BrandOpenCode,
				Status:      protocol.QuotaStatusUnsupported,
				Source:      protocol.QuotaSourceNone,
				Windows:     []protocol.UsageQuotaWindow{},
			},
		},
	}
}
