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
	return client.FormatTurnMetricsCompactLine(m, locale)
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

// reconcileTimelineMessages preserves *timelineMessage pointers and virtual row
// IDs across pool snapshot syncs while guaranteeing strictly unique positive
// virtual row IDs across the resulting msgs slice:
//  1. Matches by exact MsgKey first, preserving pm.ID on nm when valid and
//     unclaimed so previously adopted IDs stay invariant across updates.
//  2. Matches remaining rows by positive unclaimed ID.
//  3. Adopts any unused "turn-pending-*" assistant placeholder in the same turn
//     (including post-steer / post-intermediate-message placeholders such as
//     "turn-pending-*-seg-N" or "turn-pending-*-steer-*") whose ID is positive
//     and unclaimed when the next assistant segment arrives, keeping nm.MsgKey
//     while preventing virtual-list row teardown and height-cache wipes.
//  4. Runs a final uniqueness safety net over all rows (including when
//     len(prevMsgs) == 0), deterministically allocating a fresh non-colliding
//     positive ID for any row whose ID is <= 0 or already claimed.
func reconcileTimelineMessages(prevMsgs, msgs []*timelineMessage) {
	if len(msgs) == 0 {
		return
	}
	usedIDs := make(map[int]bool, len(msgs))
	finalizedID := make([]bool, len(msgs))

	if len(prevMsgs) > 0 {
		compatible := func(pm, nm *timelineMessage) bool {
			return pm != nil && nm != nil &&
				pm.Role == nm.Role &&
				(pm.PeerCard != nil) == (nm.PeerCard != nil)
		}
		prevUsed := make([]bool, len(prevMsgs))
		nextMatched := make([]bool, len(msgs))
		prevIdxByKey := make(map[string]int, len(prevMsgs))
		prevIdxByID := make(map[int]int, len(prevMsgs))
		for pi, pm := range prevMsgs {
			if pm == nil {
				continue
			}
			if pm.MsgKey != "" {
				if _, exists := prevIdxByKey[pm.MsgKey]; !exists {
					prevIdxByKey[pm.MsgKey] = pi
				}
			}
			if pm.ID > 0 {
				if _, exists := prevIdxByID[pm.ID]; !exists {
					prevIdxByID[pm.ID] = pi
				}
			}
		}

		// Pass 1: Match by exact MsgKey.
		for i, nm := range msgs {
			if nm == nil || nm.MsgKey == "" {
				continue
			}
			if pi, ok := prevIdxByKey[nm.MsgKey]; ok && !prevUsed[pi] && compatible(prevMsgs[pi], nm) {
				pm := prevMsgs[pi]
				if pm.ID > 0 && !usedIDs[pm.ID] {
					nm.ID = pm.ID
					usedIDs[nm.ID] = true
					finalizedID[i] = true
				}
				*pm = *nm
				msgs[i] = pm
				prevUsed[pi] = true
				nextMatched[i] = true
			}
		}

		// Pass 2: Match by positive unclaimed ID.
		for i, nm := range msgs {
			if nm == nil || nextMatched[i] || nm.ID <= 0 || usedIDs[nm.ID] {
				continue
			}
			if pi, ok := prevIdxByID[nm.ID]; ok && !prevUsed[pi] && compatible(prevMsgs[pi], nm) {
				pm := prevMsgs[pi]
				if pm.ID > 0 && !usedIDs[pm.ID] {
					nm.ID = pm.ID
					*pm = *nm
					msgs[i] = pm
					prevUsed[pi] = true
					nextMatched[i] = true
					usedIDs[pm.ID] = true
					finalizedID[i] = true
				}
			}
		}

		// Pass 3: Adopt an unused pending assistant placeholder in the same turn
		// only when its ID is positive and unclaimed by any already-reconciled row.
		for i, nm := range msgs {
			if nm == nil || nextMatched[i] {
				continue
			}
			if nm.Role != protocol.RoleAssistant || nm.PeerCard != nil {
				continue
			}
			bestPi := -1
			bestExact := false
			bestDist := 0
			for pi, pm := range prevMsgs {
				if prevUsed[pi] || pm == nil || pm.Role != protocol.RoleAssistant || pm.PeerCard != nil {
					continue
				}
				if pm.ID <= 0 || usedIDs[pm.ID] {
					continue
				}
				isPendingPlaceholder := strings.HasPrefix(pm.MsgKey, "turn-pending-") ||
					(pm.TurnID == "" && nm.TurnID == "" && (strings.HasPrefix(pm.MsgKey, "thought-") || strings.HasPrefix(pm.MsgKey, "tool-")))
				if !isPendingPlaceholder {
					continue
				}
				exact := nm.TurnID != "" && pm.TurnID == nm.TurnID
				if !exact && pm.TurnID != "" && nm.TurnID != "" {
					continue
				}
				dist := pi - i
				if dist < 0 {
					dist = -dist
				}
				if bestPi < 0 || (exact && !bestExact) || (exact == bestExact && dist < bestDist) {
					bestPi = pi
					bestExact = exact
					bestDist = dist
				}
			}
			if bestPi >= 0 {
				pm := prevMsgs[bestPi]
				nm.ID = pm.ID
				*pm = *nm
				msgs[i] = pm
				prevUsed[bestPi] = true
				nextMatched[i] = true
				usedIDs[pm.ID] = true
				finalizedID[i] = true
			}
		}
	}

	// Pass 4: Safety net enforcing strictly unique positive IDs across all rows,
	// including when len(prevMsgs) == 0 or colliding IDs were present upstream.
	for i, m := range msgs {
		if m == nil || finalizedID[i] {
			continue
		}
		if m.ID > 0 && !usedIDs[m.ID] {
			usedIDs[m.ID] = true
			finalizedID[i] = true
			continue
		}
		m.ID = allocateUniqueTimelineMessageID(m, i, usedIDs)
		usedIDs[m.ID] = true
		finalizedID[i] = true
	}
}

func allocateUniqueTimelineMessageID(m *timelineMessage, rowIdx int, usedIDs map[int]bool) int {
	key := ""
	if m != nil {
		key = m.MsgKey
		if key == "" {
			key = fmt.Sprintf("%s:%s:%d", m.TurnID, m.Role, rowIdx)
		}
	} else {
		key = fmt.Sprintf("row:%d", rowIdx)
	}
	for attempt := 0; attempt < 64; attempt++ {
		cand := stableIntID(fmt.Sprintf("%s#row-%d", key, attempt))
		if cand > 0 && !usedIDs[cand] {
			return cand
		}
	}
	cand := stableIntID(fmt.Sprintf("%s#fallback-%d", key, rowIdx))
	if cand <= 0 {
		cand = 1
	}
	for usedIDs[cand] {
		if cand == math.MaxInt32 {
			cand = 1
		} else {
			cand++
		}
	}
	return cand
}

// TimelineStopReasonColors returns WCAG AA (>= 4.5:1) semantic foreground and
// background colors for a non-normal assistant turn stop reason pill.
func TimelineStopReasonColors(spec ThemeSpec, reason string) (fg, bg style.Color) {
	switch normalizeDesktopStopReason(reason) {
	case "max_tokens":
		col := spec.Tokens.StatusApproval
		if !col.IsSet() {
			col = spec.BadgeWarning
		}
		return col, col.Alpha(0.14)
	case "error":
		col := spec.Tokens.StatusFailed
		if !col.IsSet() {
			col = spec.BadgeDeletion
		}
		return col, col.Alpha(0.14)
	case "cancelled":
		fg = spec.UI.TextMuted
		if !fg.IsSet() {
			fg = style.Palette.TextMuted
		}
		bg = spec.Tokens.TrayBg
		if !bg.IsSet() {
			bg = style.Palette.SurfaceHover
		}
		return fg, bg
	default:
		return style.Transparent, style.Transparent
	}
}

func (app *App) timelineStopReasonLabel(reason string) string {
	m := app.msgs()
	switch normalizeDesktopStopReason(reason) {
	case "cancelled":
		return m.TimelineStopReasonCancelled()
	case "max_tokens":
		return m.TimelineStopReasonMaxTokens()
	case "error":
		return m.TimelineStopReasonError()
	default:
		return ""
	}
}

func (app *App) isTurnMetricsExpanded(msgID int) bool {
	if app == nil || app.turnMetricsExpanded == nil {
		return false
	}
	return app.turnMetricsExpanded[msgID]
}

func (app *App) setTurnMetricsExpanded(msgID int, open bool) {
	if app == nil {
		return
	}
	if app.turnMetricsExpanded == nil {
		app.turnMetricsExpanded = make(map[int]bool)
	}
	if open {
		app.turnMetricsExpanded[msgID] = true
	} else {
		delete(app.turnMetricsExpanded, msgID)
	}
}

// renderTimelineAssistantFooter renders the compact, borderless inline footer
// beneath an assistant reply, combining OMP-style turn throughput and end-to-end
// total duration metrics, optional stop-reason status pill, and the optional diff
// summary on a single row (non-wrapping while live to avoid digit-wrap height
// oscillation; reserving assistantMetaRowH before token 1 arrives so mounting
// turn-metrics causes a 0px vertical jump), with a click-to-toggle inline
// breakdown drawer whose expansion state persists across virtual list unmounts.
func (app *App) renderTimelineAssistantFooter(threadID string, msgID int, msgIdxFn func() int) {
	c := ui.Current()
	expanded := ui.NewSignal(app.isTurnMetricsExpanded(msgID))

	type assistantFooterKey struct {
		isLive     bool
		stopReason string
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
		isLive := !curMsg.Done && curMsg.Role == protocol.RoleAssistant && curMsg.PeerCard == nil
		stopReason := ""
		if curMsg.Done && curMsg.Role == protocol.RoleAssistant && curMsg.PeerCard == nil {
			stopReason = normalizeDesktopStopReason(curMsg.StopReason)
		}
		canExport := curMsg.Role == protocol.RoleAssistant && curMsg.Done && strings.TrimSpace(curMsg.Content) != ""
		hasTables := false
		hasOutline := false
		if canExport {
			meta := app.cachedMarkdownMeta(curMsg.Content, false)
			hasTables = meta.hasTables
			hasOutline = meta.hasOutline
		}
		return assistantFooterKey{
			isLive:     isLive,
			stopReason: stopReason,
			hasMetrics: curMsg.TurnMetrics.HasDisplayData(),
			hasDiff:    curMsg.ShowFilesChip && app.threadIsGit(curTh),
			canExport:  canExport,
			hasTables:  hasTables,
			hasOutline: hasOutline,
		}
	}, func(fk assistantFooterKey) {
		if !fk.hasMetrics && !fk.hasDiff && !fk.canExport && fk.stopReason == "" {
			if fk.isLive {
				ui.Box().Key(fmt.Sprintf("asst-footer-slot-%d", msgID)).
					AccessHidden(true).
					Style(
						style.Width(style.Fill),
						style.Height(assistantMetaRowH),
					)
			}
			return
		}
		ui.Column().Key(fmt.Sprintf("asst-footer-%d", msgID)).
			Style(style.Width(style.Fill), style.Gap(Space1)).
			Children(func() {
				ui.Row().Style(
					style.Width(style.Fill),
					style.MinHeight(assistantMetaRowH),
					style.Wrap(!fk.isLive),
					style.Align(style.Center),
					style.Gap(SpaceSnug),
				).Children(func() {
					if fk.stopReason != "" {
						reason := fk.stopReason
						ui.Text(func() string {
							app.themeRev.Get()
							return app.timelineStopReasonLabel(reason)
						}).Key(fmt.Sprintf("asst-stop-reason-%d", msgID)).
							Role(ui.RoleStatus).
							Style(
								style.Font(platformChatFont()),
								style.FontSize(chatBadgeFontSize),
								style.FontWeight(style.Medium),
								style.SingleLine(true),
								style.NoShrink(true),
								style.Padding(1, SpaceTight),
								style.Radius(RadiusSM),
								style.Dynamic(func() style.Attr {
									app.themeRev.Get()
									spec := app.currentTheme()
									fg, bg := TimelineStopReasonColors(spec, reason)
									if reason == "cancelled" {
										return style.Of(
											style.TextColor(fg),
											style.Background(bg),
											style.BorderWidth(1),
											style.BorderColor(spec.Tokens.HairlineBorder),
										)
									}
									return style.Of(
										style.TextColor(fg),
										style.Background(bg),
										style.BorderWidth(0),
									)
								}),
							)
					}
					if fk.hasMetrics {
						app.renderTimelineTurnMetricsChip(c, threadID, msgID, msgIdxFn, expanded)
					}
					if fk.hasDiff {
						ui.DynamicOn(func() diffSummaryRef {
							app.timelineRev.Get()
							app.sidebarRev.Get()
							app.shellRev.Get()
							curTh, curMsg := app.resolveTimelineMessage(threadID, msgID, msgIdxFn)
							if curTh == nil || curMsg == nil || !curMsg.ShowFilesChip || !app.threadIsGit(curTh) {
								return diffSummaryRef{}
							}
							return diffSummaryRef{show: true, th: curTh, msg: curMsg}
						}, func(ref diffSummaryRef) {
							if !ref.show {
								return
							}
							app.renderTimelineDiffSummaryChip(ref.th, ref.msg, !fk.hasMetrics && fk.stopReason == "")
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

type turnMetricsChipShapeKey struct {
	show             bool
	hasSpeed         bool
	hasDuration      bool
	hasFallbackTotal bool
	hasDetails       bool
}

func (app *App) renderTimelineTurnMetricsChip(
	c *ui.Context,
	threadID string,
	msgID int,
	msgIdxFn func() int,
	expanded *ui.Signal[bool],
) {
	readMetrics := func() (*client.TurnMetrics, string) {
		app.timelineRev.Get()
		app.themeRev.Get()
		app.settingsRev.Get()
		loc := app.effectiveLocale()
		_, curMsg := app.resolveTimelineMessage(threadID, msgID, msgIdxFn)
		if curMsg == nil || !curMsg.TurnMetrics.HasDisplayData() {
			return nil, loc
		}
		return curMsg.TurnMetrics, loc
	}

	ui.DynamicOn(func() turnMetricsChipShapeKey {
		m, loc := readMetrics()
		if m == nil {
			return turnMetricsChipShapeKey{}
		}
		hasSpeed := client.FormatThroughputTPS(m.TokensPerSec, m.IsEstimated) != ""
		hasDuration := client.FormatTurnDurationMs(m.DurationMs) != ""
		hasFallbackTotal := !hasSpeed && !hasDuration && client.FormatTurnTokenTotal(m.TotalTokens, loc, m.IsEstimated) != ""
		hasDetails := hasSpeed || hasDuration ||
			client.FormatTurnTokenTotal(m.TotalTokens, loc, m.IsEstimated) != "" ||
			m.InputTokens > 0 || m.OutputTokens > 0 || m.ReasoningTokens > 0 ||
			m.CachedTokens > 0 || m.CacheWriteTokens > 0 ||
			client.FormatTurnDurationMs(m.TTFTMs) != ""
		if !hasSpeed && !hasDuration && !hasFallbackTotal && !hasDetails {
			return turnMetricsChipShapeKey{}
		}
		return turnMetricsChipShapeKey{
			show:             true,
			hasSpeed:         hasSpeed,
			hasDuration:      hasDuration,
			hasFallbackTotal: hasFallbackTotal,
			hasDetails:       hasDetails,
		}
	}, func(shape turnMetricsChipShapeKey) {
		if !shape.show {
			return
		}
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
			style.Dynamic(func() style.Attr {
				app.themeRev.Get()
				spec := app.currentTheme()
				return style.Of(
					style.Background(spec.Transparent),
					style.Hover(style.Background(style.Palette.SurfaceHover)),
					style.Pressed(style.Background(spec.Tokens.MenuSelectedBg)),
				)
			}),
		}
		if shape.hasDetails {
			btnAttrs = append(btnAttrs, style.Cursor(style.CursorPointer))
		}

		btn := ui.ButtonBase().Key(fmt.Sprintf("turn-metrics-btn-%d", msgID)).
			Role(ui.RoleButton).
			Group().
			Label(func() string {
				m, loc := readMetrics()
				return formatTurnMetricsA11yLabel(m, loc)
			}).
			Tooltip(func() string {
				m, loc := readMetrics()
				return formatTurnMetricsTooltip(m, loc)
			}).
			KeepFocus().
			TabStop(false).
			Style(btnAttrs...)

		if shape.hasDetails {
			btn.Expanded(func() bool { return expanded.Get() })
			btn.OnClick(func() {
				next := !expanded.Peek()
				app.setTurnMetricsExpanded(msgID, next)
				expanded.Set(next)
			})
		}

		btn.Children(func() {
			if shape.hasSpeed {
				gaugeBox := ui.Box().Key(fmt.Sprintf("turn-metrics-gauge-%d", msgID)).
					AccessHidden(true).
					Style(
						style.Width(turnMetricsGaugeW),
						style.Height(turnMetricsGaugeH),
						style.NoShrink(true),
					)
				var (
					tps      float64
					tierCol  style.Color
					mutedCol style.Color
					isLive   bool
					anim     bool
					rm       bool
				)
				ui.Effect(func() {
					m, _ := readMetrics()
					spec := app.currentTheme()
					muted := style.Palette.TextMuted
					if spec.UI != nil && spec.UI.TextMuted.IsSet() {
						muted = spec.UI.TextMuted
					}
					if m != nil {
						tps = m.TokensPerSec
						tierCol = ThroughputTierColor(spec, client.ThroughputSpeedTier(m.TokensPerSec))
						mutedCol = muted
						isLive = m.IsLive
					} else {
						tps = 0
						tierCol = muted
						mutedCol = muted
						isLive = false
					}
					anim = isLive && app.shouldAnimateThinkingIn(c)
					rm = c != nil && c.Preferences().ReduceMotion
					gaugeBox.Repaint()
				})
				gaugeBox.Draw(func(p *ui.Painter, r ui.Rect) {
					drawThroughputBars(p, r, tps, tierCol, mutedCol, isLive, anim, rm)
				})

				ui.Text(func() string {
					m, _ := readMetrics()
					if m == nil {
						return ""
					}
					return client.FormatThroughputTPS(m.TokensPerSec, m.IsEstimated)
				}).Style(
					style.Font(platformChatFont()),
					style.FontSize(chatDetailFontSize),
					style.FontFeatures("tnum"),
					style.SingleLine(true),
					style.NoShrink(true),
					style.TextColor(func() style.Color {
						m, _ := readMetrics()
						var curTPS float64
						if m != nil {
							curTPS = m.TokensPerSec
						}
						return ThroughputTierColor(app.currentTheme(), client.ThroughputSpeedTier(curTPS))
					}),
				)
			}

			if shape.hasSpeed && shape.hasDuration {
				ui.Text("·").
					Style(
						style.FontSize(chatDetailFontSize),
						style.SingleLine(true),
						style.NoShrink(true),
						style.TextColor(style.Palette.TextMuted),
					)
			}

			if shape.hasDuration {
				ui.Text(func() string {
					m, _ := readMetrics()
					if m == nil {
						return ""
					}
					return client.FormatTurnDurationMs(m.DurationMs)
				}).Style(
					style.Font(platformChatFont()),
					style.FontSize(chatDetailFontSize),
					style.FontFeatures("tnum"),
					style.SingleLine(true),
					style.NoShrink(true),
					mutedToInk,
				)
			}

			if shape.hasFallbackTotal {
				ui.Text(func() string {
					m, loc := readMetrics()
					if m == nil {
						return ""
					}
					return client.FormatTurnTokenTotal(m.TotalTokens, loc, m.IsEstimated)
				}).Style(
					style.Font(platformChatFont()),
					style.FontSize(chatDetailFontSize),
					style.FontFeatures("tnum"),
					style.SingleLine(true),
					style.NoShrink(true),
					mutedToInk,
				)
			}

			if shape.hasDetails {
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
									style.Font(platformChatFont()),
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
