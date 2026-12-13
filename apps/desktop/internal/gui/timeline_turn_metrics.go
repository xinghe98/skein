package gui

import (
	"fmt"
	"math"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/apps/desktop/locales"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	turnMetricsBarCount       = 5
	turnMetricsGaugeW         = float32(22)
	turnMetricsGaugeH         = float32(10)
	turnMetricsLiveLoaderSize = float32(10)
	turnMetricsLiveFPS        = 15
	turnMetricsPulsePeriodSec = 1.35
)

var turnMetricsBarHeightFracs = [turnMetricsBarCount]float32{0.40, 0.55, 0.70, 0.85, 1.00}

// ThroughputTierColor maps a canonical Layer 1 ThroughputTier onto its WCAG AA
// semantic color from ThemeSpec without any raw color literals.
func ThroughputTierColor(spec ThemeSpec, tier client.ThroughputTier) style.Color {
	muted := style.Palette.TextMuted
	if spec.UI != nil && spec.UI.TextMuted.IsSet() {
		muted = spec.UI.TextMuted
	}
	switch tier {
	case client.ThroughputTierFast:
		if spec.Tokens.StatusDone.IsSet() {
			return spec.Tokens.StatusDone
		}
		return muted
	case client.ThroughputTierSteady:
		if spec.Tokens.StatusWorking.IsSet() {
			return spec.Tokens.StatusWorking
		}
		return muted
	default:
		return muted
	}
}

// drawThroughputBars paints the OMP-style 5-bar micro throughput equalizer
// inside r. In live animated mode it gently breathes the leading lit bar at
// 15fps; in static, headless, or ReduceMotion modes it paints deterministically
// without scheduling animation frames.
func drawThroughputBars(
	p *ui.Painter,
	r ui.Rect,
	tps float64,
	litColor, mutedColor style.Color,
	isLive, animate, reduceMotion bool,
) {
	if r.W <= 2 || r.H <= 2 {
		return
	}
	litCount := client.ThroughputBarCount(tps, turnMetricsBarCount)
	litCol := resolvePainterColor(p, litColor)
	unlitCol := resolvePainterColor(p, mutedColor).Alpha(0.22)

	activeAnim := isLive && litCount > 0 && animate && !reduceMotion && !p.ReduceMotion()
	var pulse float32
	if activeAnim {
		p.AnimationFrameRate(turnMetricsLiveFPS)
		phase := (thinkingAnimSeconds(p.Now()) / turnMetricsPulsePeriodSec) * 2.0 * math.Pi
		pulse = float32(0.5 + 0.5*math.Sin(phase))
	}

	barW := float32(2.5)
	gap := float32(1.8)
	totalW := float32(turnMetricsBarCount)*barW + float32(turnMetricsBarCount-1)*gap
	if totalW > r.W {
		scale := r.W / totalW
		barW *= scale
		gap *= scale
		totalW = r.W
	}
	startX := r.X + (r.W-totalW)*0.5
	radius := min(barW*0.5, float32(1.2))

	for i := 0; i < turnMetricsBarCount; i++ {
		frac := turnMetricsBarHeightFracs[i]
		h := max(float32(2.0), r.H*frac)
		col := unlitCol
		if i < litCount {
			col = litCol
			if activeAnim && i == litCount-1 {
				h = max(float32(2.0), h*(0.88+0.12*pulse))
				col = litCol.Alpha(0.62 + 0.38*pulse)
			}
		}
		x := startX + float32(i)*(barW+gap)
		y := r.Y + r.H - h
		p.Fill(ui.Rect{X: x, Y: y, W: barW, H: h}, col, radius)
	}
}

// turnMetricsDetailRow represents a single structured metric entry inside the
// expanded turn-metrics detail card, pairing a concise localized label and
// human-friendly explanation with its tabular formatted value.
type turnMetricsDetailRow struct {
	Key          string
	Label        string
	Hint         string
	Value        string
	UseTierColor bool
}

// buildTurnMetricsDetailRows returns the ordered structured breakdown rows
// (Speed, Total, Input, Output, Reasoning, Cache read, Cache write, Duration,
// TTFT), omitting any zero or empty fields.
func buildTurnMetricsDetailRows(m *client.TurnMetrics, locale string) []turnMetricsDetailRow {
	if !m.HasDisplayData() {
		return nil
	}
	msgs := locales.In(locale)
	rows := make([]turnMetricsDetailRow, 0, 9)
	if m.TokensPerSec > 0 {
		if speed := client.FormatThroughputTPS(m.TokensPerSec, m.IsEstimated); speed != "" {
			rows = append(rows, turnMetricsDetailRow{
				Key:          "speed",
				Label:        msgs.TimelineTurnMetricsLabelSpeed(),
				Hint:         msgs.TimelineTurnMetricsHintSpeed(),
				Value:        speed,
				UseTierColor: true,
			})
		}
	}
	if m.TotalTokens > 0 {
		if total := client.FormatTurnTokenTotal(m.TotalTokens, locale, m.IsEstimated); total != "" {
			rows = append(rows, turnMetricsDetailRow{
				Key:   "total",
				Label: msgs.TimelineTurnMetricsLabelTotal(),
				Hint:  msgs.TimelineTurnMetricsHintTotal(),
				Value: total,
			})
		}
	}
	if m.InputTokens > 0 {
		rows = append(rows, turnMetricsDetailRow{
			Key:   "input",
			Label: msgs.TimelineTurnMetricsLabelInput(),
			Hint:  msgs.TimelineTurnMetricsHintInput(),
			Value: client.FormatCompactTokensForLocale(m.InputTokens, locale) + " tok",
		})
	}
	if m.OutputTokens > 0 {
		rows = append(rows, turnMetricsDetailRow{
			Key:   "output",
			Label: msgs.TimelineTurnMetricsLabelOutput(),
			Hint:  msgs.TimelineTurnMetricsHintOutput(),
			Value: client.FormatCompactTokensForLocale(m.OutputTokens, locale) + " tok",
		})
	}
	if m.ReasoningTokens > 0 {
		rows = append(rows, turnMetricsDetailRow{
			Key:   "reasoning",
			Label: msgs.TimelineTurnMetricsLabelReasoning(),
			Hint:  msgs.TimelineTurnMetricsHintReasoning(),
			Value: client.FormatCompactTokensForLocale(m.ReasoningTokens, locale) + " tok",
		})
	}
	if m.CachedTokens > 0 {
		rows = append(rows, turnMetricsDetailRow{
			Key:   "cached",
			Label: msgs.TimelineTurnMetricsLabelCached(),
			Hint:  msgs.TimelineTurnMetricsHintCached(),
			Value: client.FormatCompactTokensForLocale(m.CachedTokens, locale) + " tok",
		})
	}
	if m.CacheWriteTokens > 0 {
		rows = append(rows, turnMetricsDetailRow{
			Key:   "cache_write",
			Label: msgs.TimelineTurnMetricsLabelCacheWrite(),
			Hint:  msgs.TimelineTurnMetricsHintCacheWrite(),
			Value: client.FormatCompactTokensForLocale(m.CacheWriteTokens, locale) + " tok",
		})
	}
	if m.DurationMs > 0 {
		if dur := client.FormatTurnDurationMs(m.DurationMs); dur != "" {
			rows = append(rows, turnMetricsDetailRow{
				Key:   "duration",
				Label: msgs.TimelineTurnMetricsLabelDuration(),
				Hint:  msgs.TimelineTurnMetricsHintDuration(),
				Value: dur,
			})
		}
	}
	if m.TTFTMs > 0 {
		if ttft := client.FormatTurnDurationMs(m.TTFTMs); ttft != "" {
			rows = append(rows, turnMetricsDetailRow{
				Key:   "ttft",
				Label: msgs.TimelineTurnMetricsLabelTtft(),
				Hint:  msgs.TimelineTurnMetricsHintTtft(),
				Value: ttft,
			})
		}
	}
	return rows
}

// formatTurnMetricsDetailParts returns the ordered localized breakdown chips
// (In · Out · Reason · Cache · Cache write · Time · TTFT), omitting any zero fields.
func formatTurnMetricsDetailParts(m *client.TurnMetrics, locale string) []string {
	if !m.HasDisplayData() {
		return nil
	}
	msgs := locales.In(locale)
	parts := make([]string, 0, 7)
	if m.InputTokens > 0 {
		parts = append(parts, msgs.TimelineTurnMetricsDetailInput(client.FormatCompactTokensForLocale(m.InputTokens, locale)))
	}
	if m.OutputTokens > 0 {
		parts = append(parts, msgs.TimelineTurnMetricsDetailOutput(client.FormatCompactTokensForLocale(m.OutputTokens, locale)))
	}
	if m.ReasoningTokens > 0 {
		parts = append(parts, msgs.TimelineTurnMetricsDetailReasoning(client.FormatCompactTokensForLocale(m.ReasoningTokens, locale)))
	}
	if m.CachedTokens > 0 {
		parts = append(parts, msgs.TimelineTurnMetricsDetailCached(client.FormatCompactTokensForLocale(m.CachedTokens, locale)))
	}
	if m.CacheWriteTokens > 0 {
		parts = append(parts, msgs.TimelineTurnMetricsDetailCacheWrite(client.FormatCompactTokensForLocale(m.CacheWriteTokens, locale)))
	}
	if dur := client.FormatTurnDurationMs(m.DurationMs); dur != "" {
		parts = append(parts, msgs.TimelineTurnMetricsDetailDuration(dur))
	}
	if ttft := client.FormatTurnDurationMs(m.TTFTMs); ttft != "" {
		parts = append(parts, msgs.TimelineTurnMetricsDetailTtft(ttft))
	}
	return parts
}

// formatTurnMetricsTooltip builds the localized hover tooltip containing the
// full breakdown (Speed · Total · In · Out · Reason · Cache · Time · TTFT),
// omitting zero fields.
func formatTurnMetricsTooltip(m *client.TurnMetrics, locale string) string {
	if !m.HasDisplayData() {
		return ""
	}
	msgs := locales.In(locale)
	parts := make([]string, 0, 9)
	if speed := client.FormatThroughputTPS(m.TokensPerSec, m.IsEstimated); speed != "" {
		parts = append(parts, msgs.TimelineTurnMetricsDetailSpeed(speed))
	}
	if total := client.FormatTurnTokenTotal(m.TotalTokens, locale, m.IsEstimated); total != "" {
		parts = append(parts, msgs.TimelineTurnMetricsDetailTotal(total))
	}
	parts = append(parts, formatTurnMetricsDetailParts(m, locale)...)
	if m.IsLive {
		parts = append(parts, msgs.TimelineTurnMetricsLive())
	} else if m.IsEstimated {
		parts = append(parts, msgs.TimelineTurnMetricsEstimated())
	}
	return strings.Join(parts, " · ")
}

// formatTurnMetricsA11yLabel formats the concise accessible label for the
// assistant reply turn-metrics toggle row.
func formatTurnMetricsA11yLabel(m *client.TurnMetrics, locale string) string {
	if !m.HasDisplayData() {
		return ""
	}
	compact := client.FormatTurnMetricsCompactLine(m, locale)
	msgs := locales.In(locale)
	switch {
	case m.IsLive:
		if compact == "" {
			return msgs.TimelineTurnMetricsLive()
		}
		return compact + " · " + msgs.TimelineTurnMetricsLive()
	case m.IsEstimated:
		if compact == "" {
			return msgs.TimelineTurnMetricsEstimated()
		}
		return compact + " · " + msgs.TimelineTurnMetricsEstimated()
	default:
		return compact
	}
}

type turnMetricsKey struct {
	show         bool
	tpsTenths    int64
	totalTokens  int64
	inTok        int64
	outTok       int64
	reasonTok    int64
	cachedTok    int64
	cacheWrite   int64
	durationMs   int64
	activeMs     int64
	ttftMs       int64
	isLive       bool
	isEstimated  bool
	locale       string
	themeRev     uint64
	animate      bool
	reduceMotion bool
}

func (app *App) resolveTurnMetricsKey(c *ui.Context, threadID string, msgID int, msgIdxFn func() int) turnMetricsKey {
	app.timelineRev.Get()
	tRev := app.themeRev.Get()
	loc := app.effectiveLocale()
	_, curMsg := app.resolveTimelineMessage(threadID, msgID, msgIdxFn)
	if curMsg == nil || !curMsg.TurnMetrics.HasDisplayData() {
		return turnMetricsKey{themeRev: tRev}
	}
	m := curMsg.TurnMetrics
	tpsTenths := int64(math.Round(m.TokensPerSec * 10.0))
	if tpsTenths < 0 {
		tpsTenths = 0
	}
	return turnMetricsKey{
		show:         true,
		tpsTenths:    tpsTenths,
		totalTokens:  m.TotalTokens,
		inTok:        m.InputTokens,
		outTok:       m.OutputTokens,
		reasonTok:    m.ReasoningTokens,
		cachedTok:    m.CachedTokens,
		cacheWrite:   m.CacheWriteTokens,
		durationMs:   m.DurationMs,
		activeMs:     m.ActiveStreamMs,
		ttftMs:       m.TTFTMs,
		isLive:       m.IsLive,
		isEstimated:  m.IsEstimated,
		locale:       loc,
		themeRev:     tRev,
		animate:      app.shouldAnimateThinkingIn(c),
		reduceMotion: c.Preferences().ReduceMotion,
	}
}

func turnMetricsFromKey(k turnMetricsKey) *client.TurnMetrics {
	return &client.TurnMetrics{
		TokensPerSec:     float64(k.tpsTenths) / 10.0,
		TotalTokens:      k.totalTokens,
		InputTokens:      k.inTok,
		OutputTokens:     k.outTok,
		ReasoningTokens:  k.reasonTok,
		CachedTokens:     k.cachedTok,
		CacheWriteTokens: k.cacheWrite,
		DurationMs:       k.durationMs,
		ActiveStreamMs:   k.activeMs,
		TTFTMs:           k.ttftMs,
		IsLive:           k.isLive,
		IsEstimated:      k.isEstimated,
	}
}

// renderTimelineAssistantFooter renders the compact, borderless inline footer
// beneath an assistant reply, combining OMP-style turn throughput/token metrics
// and the optional diff summary on a single wrap-enabled row to preserve
// high-density vertical space, with a click-to-toggle inline breakdown drawer.
func (app *App) renderTimelineAssistantFooter(threadID string, msgID int, msgIdxFn func() int) {
	c := ui.Current()
	expanded := ui.NewSignal(false)

	type assistantFooterKey struct {
		hasMetrics bool
		hasDiff    bool
		canExport  bool
		hasTables  bool
		hasOutline bool
	}
	type diffSummaryRef struct {
		show bool
		th   *threadItem
		msg  *timelineMessage
	}

	ui.DynamicOn(func() assistantFooterKey {
		app.timelineRev.Get()
		app.sidebarRev.Get()
		app.shellRev.Get()
		curTh, curMsg := app.resolveTimelineMessage(threadID, msgID, msgIdxFn)
		if curTh == nil || curMsg == nil {
			return assistantFooterKey{}
		}
		canExport := curMsg.Role == protocol.RoleAssistant && curMsg.Done && strings.TrimSpace(curMsg.Content) != ""
		hasTables := false
		hasOutline := false
		if canExport {
			hasTables = len(client.ExtractMarkdownTables(curMsg.Content)) > 0
			hasOutline = len(client.ExtractMarkdownOutline(curMsg.Content)) >= 2
		}
		return assistantFooterKey{
			hasMetrics: curMsg.TurnMetrics.HasDisplayData(),
			hasDiff:    curMsg.ShowFilesChip,
			canExport:  canExport,
			hasTables:  hasTables,
			hasOutline: hasOutline,
		}
	}, func(fk assistantFooterKey) {
		if !fk.hasMetrics && !fk.hasDiff && !fk.canExport {
			return
		}
		ui.Column().Key(fmt.Sprintf("asst-footer-%d", msgID)).
			Style(style.Width(style.Fill), style.Gap(Space1)).
			Children(func() {
				ui.Row().Style(
					style.Width(style.Fill),
					style.Wrap(true),
					style.Align(style.Center),
					style.Gap(SpaceSnug),
				).Children(func() {
					if fk.hasMetrics {
						app.renderTimelineTurnMetricsChip(c, threadID, msgID, msgIdxFn, expanded)
					}
					if fk.hasDiff {
						ui.DynamicOn(func() diffSummaryRef {
							app.timelineRev.Get()
							app.sidebarRev.Get()
							app.shellRev.Get()
							curTh, curMsg := app.resolveTimelineMessage(threadID, msgID, msgIdxFn)
							if curTh == nil || curMsg == nil || !curMsg.ShowFilesChip {
								return diffSummaryRef{}
							}
							return diffSummaryRef{show: true, th: curTh, msg: curMsg}
						}, func(ref diffSummaryRef) {
							if !ref.show {
								return
							}
							app.renderTimelineDiffSummaryChip(ref.th, ref.msg, !fk.hasMetrics)
						})
					}
					if fk.canExport {
						app.renderAssistantOfficeExportPills(threadID, msgID, msgIdxFn, fk.hasTables, fk.hasOutline)
					}
				})

				if fk.hasMetrics {
					app.renderTimelineTurnMetricsDetailDrawer(c, threadID, msgID, msgIdxFn, expanded)
				}
			})
	})
}

func (app *App) renderTimelineTurnMetricsChip(
	c *ui.Context,
	threadID string,
	msgID int,
	msgIdxFn func() int,
	expanded *ui.Signal[bool],
) {
	ui.DynamicOn(func() turnMetricsKey {
		return app.resolveTurnMetricsKey(c, threadID, msgID, msgIdxFn)
	}, func(k turnMetricsKey) {
		if !k.show {
			return
		}
		spec := app.currentTheme()
		msgs := locales.In(k.locale)
		metrics := turnMetricsFromKey(k)

		speedText := client.FormatThroughputTPS(metrics.TokensPerSec, metrics.IsEstimated)
		totalText := client.FormatTurnTokenTotal(metrics.TotalTokens, k.locale, metrics.IsEstimated)
		tier := client.ThroughputSpeedTier(metrics.TokensPerSec)
		tierCol := ThroughputTierColor(spec, tier)
		mutedCol := style.Palette.TextMuted
		if spec.UI != nil && spec.UI.TextMuted.IsSet() {
			mutedCol = spec.UI.TextMuted
		}
		detailRows := buildTurnMetricsDetailRows(metrics, k.locale)
		hasDetails := len(detailRows) > 0
		tooltipText := formatTurnMetricsTooltip(metrics, k.locale)
		a11yLabel := formatTurnMetricsA11yLabel(metrics, k.locale)

		mutedToInk := style.Of(
			style.TextColor(style.Palette.TextMuted),
			style.GroupHover(style.TextColor(style.Palette.Text)),
			style.GroupPressed(style.TextColor(style.Palette.Text)),
		)

		btnAttrs := []style.Attr{
			style.Height(assistantMetaRowH),
			style.Padding(0, SpaceTight),
			style.Margin(0, 0, 0, -SpaceTight),
			style.Radius(RadiusSM),
			style.Gap(SpaceTight),
			style.Align(style.Center),
			transitionInteractiveColors().attr(),
			style.Background(spec.Transparent),
			style.Hover(style.Background(style.Palette.SurfaceHover)),
			style.Pressed(style.Background(spec.Tokens.MenuSelectedBg)),
		}
		if hasDetails {
			btnAttrs = append(btnAttrs, style.Cursor(style.CursorPointer))
		}

		btn := ui.ButtonBase().Key(fmt.Sprintf("turn-metrics-btn-%d", msgID)).
			Role(ui.RoleButton).
			Group().
			Label(a11yLabel).
			Tooltip(tooltipText).
			KeepFocus().
			TabStop(false).
			Style(btnAttrs...)

		if hasDetails {
			btn.Expanded(func() bool { return expanded.Get() })
			btn.OnClick(func() {
				expanded.Set(!expanded.Peek())
			})
		}

		btn.Children(func() {
			if speedText != "" {
				tps := metrics.TokensPerSec
				isLive := metrics.IsLive
				anim := k.animate
				rm := k.reduceMotion
				ui.Box().Key(fmt.Sprintf("turn-metrics-gauge-%d", msgID)).
					AccessHidden(true).
					Style(
						style.Width(turnMetricsGaugeW),
						style.Height(turnMetricsGaugeH),
						style.NoShrink(true),
					).
					Draw(func(p *ui.Painter, r ui.Rect) {
						drawThroughputBars(p, r, tps, tierCol, mutedCol, isLive, anim, rm)
					})

				ui.Text(speedText).
					Style(
						style.FontSize(chatDetailFontSize),
						style.FontFeatures("tnum"),
						style.SingleLine(true),
						style.NoShrink(true),
						style.TextColor(tierCol),
					)
			}

			if speedText != "" && totalText != "" {
				ui.Text("·").
					Style(
						style.FontSize(chatDetailFontSize),
						style.SingleLine(true),
						style.NoShrink(true),
						style.TextColor(style.Palette.TextMuted),
					)
			}

			if totalText != "" {
				ui.Text(totalText).
					Style(
						style.FontSize(chatDetailFontSize),
						style.FontFeatures("tnum"),
						style.SingleLine(true),
						style.NoShrink(true),
						mutedToInk,
					)
			}

			if metrics.IsLive {
				liveCol := spec.Tokens.StatusWorking
				anim := k.animate
				rm := k.reduceMotion
				ui.Row().Key(fmt.Sprintf("turn-metrics-live-%d", msgID)).
					Style(
						style.Align(style.Center),
						style.Gap(Space1),
						style.Background(liveCol.Alpha(0.14)),
						style.Padding(SpaceHair, SpaceTight),
						style.Radius(RadiusPill),
						style.NoShrink(true),
					).
					Children(func() {
						ui.Box().Key(fmt.Sprintf("turn-metrics-live-loader-%d", msgID)).
							AccessHidden(true).
							Style(
								style.Width(turnMetricsLiveLoaderSize),
								style.Height(turnMetricsLiveLoaderSize),
								style.NoShrink(true),
							).
							Draw(func(p *ui.Painter, r ui.Rect) {
								drawBootSpinnerLoader(p, r, liveCol, liveCol, anim, rm)
							})
						ui.Text(msgs.TimelineTurnMetricsLive()).
							Style(
								style.FontSize(chatBadgeFontSize),
								style.FontWeight(style.Medium),
								style.SingleLine(true),
								style.NoShrink(true),
								style.TextColor(liveCol),
							)
					})
			} else if metrics.IsEstimated {
				ui.Text(msgs.TimelineTurnMetricsEstimated()).
					Key(fmt.Sprintf("turn-metrics-est-%d", msgID)).
					Style(
						style.FontSize(chatBadgeFontSize),
						style.SingleLine(true),
						style.NoShrink(true),
						style.TextColor(style.Palette.TextMuted),
						style.Background(spec.Tokens.TrayBg),
						style.Padding(SpaceHair, Space1),
						style.Radius(RadiusSM),
					)
			}

			if hasDetails {
				ui.Text(func() string {
					if expanded.Get() {
						return "⌄"
					}
					return "›"
				}).Style(
					style.FontSize(chatDetailFontSize),
					style.SingleLine(true),
					style.NoShrink(true),
					mutedToInk,
				)
			}
		})
	})
}

func (app *App) renderTimelineTurnMetricsDetailDrawer(
	c *ui.Context,
	threadID string,
	msgID int,
	msgIdxFn func() int,
	expanded *ui.Signal[bool],
) {
	ui.Show(func() bool { return expanded.Get() }, func() {
		ui.DynamicOn(func() turnMetricsKey {
			return app.resolveTurnMetricsKey(c, threadID, msgID, msgIdxFn)
		}, func(k turnMetricsKey) {
			if !k.show {
				return
			}
			metrics := turnMetricsFromKey(k)
			detailRows := buildTurnMetricsDetailRows(metrics, k.locale)
			if len(detailRows) == 0 {
				return
			}
			spec := app.currentTheme()
			msgs := locales.In(k.locale)
			tier := client.ThroughputSpeedTier(metrics.TokensPerSec)
			tierCol := ThroughputTierColor(spec, tier)

			ui.Column().Key(fmt.Sprintf("turn-metrics-detail-%d", msgID)).
				Style(
					style.Width(style.Fill),
					style.Padding(Space2, SpaceSnug),
					style.Gap(Space1),
					style.Radius(RadiusMD),
					transitionDisclosureBody().attr(),
					style.Background(spec.Tokens.TrayBg),
					style.BorderWidth(1),
					style.BorderColor(spec.Tokens.HairlineBorder),
				).
				Children(func() {
					for _, row := range detailRows {
						valCol := style.Palette.Text
						if row.UseTierColor {
							valCol = tierCol
						}
						ui.Row().Key(fmt.Sprintf("turn-metrics-row-%d-%s", msgID, row.Key)).
							Style(
								style.Width(style.Fill),
								style.Align(style.Center),
								style.Gap(Space2),
							).
							Children(func() {
								ui.Row().Style(
									style.Grow(1),
									style.MinWidth(0),
									style.Wrap(true),
									style.Align(style.Center),
									style.Gap(SpaceTight),
								).Children(func() {
									ui.Text(row.Label).Style(
										style.FontSize(chatDetailFontSize),
										style.FontWeight(style.Medium),
										style.SingleLine(true),
										style.NoShrink(true),
										style.TextColor(style.Palette.Text),
									)
									ui.Text(row.Hint).Style(
										style.FontSize(chatDetailFontSize),
										style.TextColor(style.Palette.TextMuted),
									)
								})
								ui.Text(row.Value).Style(
									style.Font("monospace"),
									style.FontSize(chatDetailFontSize),
									style.FontFeatures("tnum"),
									style.SingleLine(true),
									style.NoShrink(true),
									style.TextColor(valCol),
								)
							})
					}
					if metrics.IsEstimated {
						ui.Box().Key(fmt.Sprintf("turn-metrics-est-note-%d", msgID)).
							Style(
								style.Width(style.Fill),
								style.Padding(Space1, 0, 0, 0),
								style.Margin(SpaceHair, 0, 0, 0),
								style.BorderWidth(1, 0, 0, 0),
								style.BorderColor(spec.Tokens.HairlineBorder),
							).
							Children(func() {
								ui.Text(msgs.TimelineTurnMetricsHintEstimated()).Style(
									style.FontSize(chatBadgeFontSize),
									style.TextColor(style.Palette.TextMuted),
								)
							})
					}
				})
		})
	})
}
