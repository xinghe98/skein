package gui

import (
	"fmt"
	"path"
	"strings"
	"time"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/apps/desktop/locales"
	"github.com/xinghe98/skein/internal/client"
)

const (
	// liveActivityDwell delays showing a standalone live running row for
	// fast sub-250ms tool calls so they fold directly into the summary bar
	// without flashing in and vanishing.
	liveActivityDwell = 250 * time.Millisecond

	// liveActivityClockSkewGrace tolerates minor (<50ms) clock jitter while
	// immediately surfacing live items whose remote StartedAt timestamp lies
	// more than 50ms ahead of the local clock.
	liveActivityClockSkewGrace = 50 * time.Millisecond

	// activityOutputPreviewMaxRunes bounds expanded output previews in detail
	// drawers so large command logs stay fast and responsive.
	activityOutputPreviewMaxRunes = 2400
)

func activityDetailKey(foldKey, itemID string) string {
	return foldKey + "|" + itemID
}

func (app *App) isActivityItemExpanded(detailKey string) bool {
	if app.activityItemExpanded == nil {
		return false
	}
	return app.activityItemExpanded[detailKey]
}

// populateMessageActivity computes the canonical deduplicated ActivitySummary
// and legacy WorkLogFiles/WorkLogAdd/WorkLogDel fields on a projected assistant
// timeline message.
func populateMessageActivity(tm *timelineMessage) {
	if tm == nil || (len(tm.ToolCalls) == 0 && len(tm.WorkLogEntries) == 0) {
		return
	}
	tm.Activity = client.SummarizeActivity(tm.ToolCalls, tm.WorkLogEntries)
	if len(tm.Activity.EditedFiles) > 0 {
		bases := make([]string, 0, len(tm.Activity.EditedFiles))
		for _, fp := range tm.Activity.EditedFiles {
			if base := activityPathBase(fp); base != "" {
				bases = append(bases, base)
			}
		}
		if len(bases) > 0 {
			tm.WorkLogFiles = strings.Join(bases, ", ")
		}
	} else if len(tm.WorkLogEntries) > 0 && tm.WorkLogFiles == "" {
		tm.WorkLogFiles = tm.WorkLogEntries[len(tm.WorkLogEntries)-1].Title
	}
	addSum, delSum := 0, 0
	for _, it := range tm.Activity.Items {
		addSum += it.Additions
		delSum += it.Deletions
	}
	tm.WorkLogAdd = addSum
	tm.WorkLogDel = delSum
}

// resolveMessageActivity returns the precomputed ActivitySummary on msg or
// derives it on demand from ToolCalls and WorkLogEntries.
func resolveMessageActivity(msg *timelineMessage) client.ActivitySummary {
	if msg == nil {
		return client.ActivitySummary{}
	}
	if msg.Activity.HasActivity() {
		return msg.Activity
	}
	if len(msg.ToolCalls) > 0 || len(msg.WorkLogEntries) > 0 {
		return client.SummarizeActivity(msg.ToolCalls, msg.WorkLogEntries)
	}
	return client.ActivitySummary{}
}

// formatActivitySummaryText formats the compact activity summary across the
// 7 non-empty (CommandCount, ToolCount, EditedFileCount) combinations, omitting
// zero buckets and falling back gracefully for subagent-only or legacy entries.
func formatActivitySummaryText(m locales.Messages, sum client.ActivitySummary, fallbackFiles string) string {
	cmd := sum.CommandCount
	tool := sum.ToolCount
	edit := sum.EditedFileCount
	switch {
	case cmd > 0 && tool > 0 && edit > 0:
		return m.TimelineActivitySummaryAll(cmd, tool, edit)
	case cmd > 0 && tool > 0:
		return m.TimelineActivitySummaryCmdTool(cmd, tool)
	case cmd > 0 && edit > 0:
		return m.TimelineActivitySummaryCmdEdit(cmd, edit)
	case tool > 0 && edit > 0:
		return m.TimelineActivitySummaryToolEdit(tool, edit)
	case cmd > 0:
		return m.TimelineActivityRanCommands(cmd)
	case tool > 0:
		return m.TimelineActivityUsedTools(tool)
	case edit > 0:
		return m.TimelineActivityEditedFiles(edit)
	case sum.SubagentCount > 0:
		noun := m.TimelineActivitySubagentsNounOther()
		if sum.SubagentCount == 1 {
			noun = m.TimelineActivitySubagentsNounOne()
		}
		return m.TimelineActivityRanSubagents(sum.SubagentCount, noun)
	case sum.TotalCount > 0:
		return m.TimelineWorkSummary(sum.TotalCount)
	case strings.TrimSpace(fallbackFiles) != "":
		return m.TimelineEditedSummary(strings.TrimSpace(fallbackFiles))
	default:
		return ""
	}
}

// visibleLiveActivityItems filters active items through the anti-flicker dwell
// window. Under instant/headless rendering (or when StartedAt/now is zero),
// active items appear immediately; otherwise calls must remain active for at
// least liveActivityDwell before surfacing as standalone running rows, and the
// smallest remaining dwell duration is returned in nextWakeup.
func visibleLiveActivityItems(items []client.ActivityItem, now time.Time, instant bool) (visible []client.ActivityItem, nextWakeup time.Duration) {
	for _, it := range items {
		if !it.Active {
			continue
		}
		if instant || it.StartedAt.IsZero() || now.IsZero() {
			visible = append(visible, it)
			continue
		}
		elapsed := now.Sub(it.StartedAt)
		if elapsed >= liveActivityDwell || elapsed < -liveActivityClockSkewGrace {
			visible = append(visible, it)
			continue
		}
		if elapsed < 0 {
			elapsed = 0
		}
		rem := liveActivityDwell - elapsed
		if rem <= 0 {
			rem = time.Millisecond
		}
		if nextWakeup == 0 || rem < nextWakeup {
			nextWakeup = rem
		}
	}
	return visible, nextWakeup
}

func activityItemIcon(cat client.ActivityCategory) *ui.SVG {
	switch cat {
	case client.ActivityCategoryCommand:
		return iconTerminal
	case client.ActivityCategoryEdit:
		return iconFilePen
	default:
		return iconWrench
	}
}

func activityItemHasDetails(item client.ActivityItem) bool {
	return strings.TrimSpace(item.Command) != "" ||
		strings.TrimSpace(item.InputText) != "" ||
		strings.TrimSpace(item.Output) != "" ||
		strings.TrimSpace(item.Summary) != "" ||
		len(item.Locations) > 0 ||
		len(item.FilePaths) > 0
}

func activityPathBase(raw string) string {
	clean := strings.TrimSpace(strings.ReplaceAll(raw, "\\", "/"))
	if clean == "" {
		return ""
	}
	base := path.Base(clean)
	if base == "." || base == "/" {
		return ""
	}
	return base
}

func formatActivityLocation(item client.ActivityItem) string {
	if len(item.Locations) > 0 {
		loc := item.Locations[0]
		base := activityPathBase(loc.Path)
		if base == "" {
			return ""
		}
		if loc.StartLine > 0 {
			return fmt.Sprintf("%s:L%d", base, loc.StartLine)
		}
		return base
	}
	if len(item.FilePaths) == 0 {
		return ""
	}
	base := activityPathBase(item.FilePaths[0])
	if base == "" || strings.Contains(item.Title, base) {
		return ""
	}
	if len(item.FilePaths) > 1 {
		return fmt.Sprintf("%s +%d", base, len(item.FilePaths)-1)
	}
	return base
}

type activityFileDisplay struct {
	label   string
	tooltip string
}

func formatActivityFileEntries(item client.ActivityItem) []activityFileDisplay {
	if len(item.Locations) == 0 && len(item.FilePaths) == 0 {
		return nil
	}
	out := make([]activityFileDisplay, 0, len(item.Locations)+len(item.FilePaths))
	seenPath := make(map[string]bool)
	for _, loc := range item.Locations {
		raw := strings.TrimSpace(loc.Path)
		if raw == "" {
			continue
		}
		norm := path.Clean(strings.ReplaceAll(raw, "\\", "/"))
		seenPath[norm] = true
		lbl := raw
		if loc.StartLine > 0 {
			if loc.EndLine > loc.StartLine {
				lbl = fmt.Sprintf("%s:L%d-L%d", raw, loc.StartLine, loc.EndLine)
			} else {
				lbl = fmt.Sprintf("%s:L%d", raw, loc.StartLine)
			}
		}
		out = append(out, activityFileDisplay{label: lbl, tooltip: lbl})
	}
	for _, raw := range item.FilePaths {
		p := strings.TrimSpace(raw)
		if p == "" {
			continue
		}
		norm := path.Clean(strings.ReplaceAll(p, "\\", "/"))
		if seenPath[norm] {
			continue
		}
		seenPath[norm] = true
		out = append(out, activityFileDisplay{label: p, tooltip: p})
	}
	return out
}

func formatActivityDuration(ms int64) string {
	if ms <= 0 {
		return ""
	}
	switch {
	case ms < 1000:
		return fmt.Sprintf("%dms", ms)
	case ms < 10_000:
		return fmt.Sprintf("%.1fs", float64(ms)/1000.0)
	case ms < 60_000:
		return fmt.Sprintf("%ds", ms/1000)
	default:
		sec := ms / 1000
		return fmt.Sprintf("%dm %ds", sec/60, sec%60)
	}
}

func truncateActivityOutput(raw string, maxRunes int) (preview string, truncated bool, shownChars int) {
	trimmed := strings.TrimRight(raw, "\r\n")
	count := utf8.RuneCountInString(trimmed)
	if maxRunes > 0 && count > maxRunes {
		runes := []rune(trimmed)
		return strings.TrimRight(string(runes[:maxRunes]), " \t\r\n"), true, maxRunes
	}
	return trimmed, false, count
}

func formatActivityDetailCopyText(m locales.Messages, item client.ActivityItem) string {
	var sections []string
	if cmd := strings.TrimSpace(item.Command); cmd != "" {
		sections = append(sections, m.TimelineActivityDetailCommand()+":\n"+cmd)
	}
	if summary := strings.TrimSpace(item.Summary); summary != "" {
		sections = append(sections, summary)
	}
	if files := formatActivityFileEntries(item); len(files) > 0 {
		labels := make([]string, 0, len(files))
		for _, f := range files {
			labels = append(labels, f.label)
		}
		sections = append(sections, m.TimelineActivityDetailFiles()+":\n"+strings.Join(labels, "\n"))
	}
	if inputText := strings.TrimSpace(item.InputText); inputText != "" && strings.TrimSpace(item.Command) == "" {
		sections = append(sections, m.TimelineActivityDetailInput()+":\n"+inputText)
	}
	if output := strings.TrimRight(item.Output, "\r\n"); strings.TrimSpace(output) != "" {
		sections = append(sections, m.TimelineActivityDetailOutput()+":\n"+output)
	}
	if len(sections) == 0 {
		return strings.TrimSpace(item.Title)
	}
	return strings.Join(sections, "\n\n")
}

func activityItemStatusBadge(m locales.Messages, spec ThemeSpec, status string) (string, s.Color) {
	switch client.NormalizeActivityStatus(status) {
	case "done":
		return m.ToolCallDone(), spec.Tokens.StatusDone
	case "failed":
		return m.ToolCallFailed(), spec.Tokens.StatusFailed
	default:
		return m.ToolCallRunning(), spec.Tokens.StatusWorking
	}
}

type indexedActivityItem struct {
	idx  int
	item client.ActivityItem
}

// renderTimelineActivitySection renders the horizontal bordered
// activity summary bar ("横框"), steady anti-flicker live running rows,
// subagent chips, and click-to-expand detail panel for an assistant turn.
func (app *App) renderTimelineActivitySection(_ ThemeSpec, msg *timelineMessage) {
	c := ui.Current()
	if msg == nil {
		return
	}

	dwellTick := ui.NewSignal(uint64(0))

	hasActivityFn := func() bool {
		app.timelineRev.Get()
		app.themeRev.Get()
		sum := resolveMessageActivity(msg)
		if len(sum.Items) == 0 && strings.TrimSpace(msg.WorkLogFiles) == "" {
			return false
		}
		return formatActivitySummaryText(app.msgs(), sum, msg.WorkLogFiles) != ""
	}

	ui.Show(hasActivityFn, func() {
		foldKey := msg.toolFoldKey()

		// Schedule anti-flicker dwell wakeups without spinning GPU frames.
		type dwellKey struct {
			activeCount int
			timelineRev uint64
			tick        uint64
		}
		ui.Watch(func() dwellKey {
			rev := app.timelineRev.Get()
			tick := dwellTick.Get()
			sum := resolveMessageActivity(msg)
			if sum.ActiveCount <= 0 {
				return dwellKey{}
			}
			return dwellKey{
				activeCount: sum.ActiveCount,
				timelineRev: rev,
				tick:        tick,
			}
		}, func(cur, _ dwellKey) {
			if cur.activeCount <= 0 {
				return
			}
			instant := app.headless || c.Instant()
			if instant || app.isToolsExpanded(msg) || app.hasToolsExplicitToggle(msg) {
				return
			}
			sum := resolveMessageActivity(msg)
			if sum.ActiveCount <= 0 {
				return
			}
			liveCandidates := make([]client.ActivityItem, 0, sum.ActiveCount)
			for _, it := range sum.Items {
				if it.Active && it.Category != client.ActivityCategorySubagent {
					liveCandidates = append(liveCandidates, it)
				}
			}
			_, nextWakeup := visibleLiveActivityItems(liveCandidates, c.Now(), false)
			if nextWakeup > 0 {
				cancel := c.After(nextWakeup, func() {
					dwellTick.Set(dwellTick.Peek() + 1)
				})
				ui.OnCleanup(cancel)
			}
		})

		summaryTextFn := func() string {
			app.timelineRev.Get()
			app.themeRev.Get()
			return formatActivitySummaryText(app.msgs(), resolveMessageActivity(msg), msg.WorkLogFiles)
		}

		expandedFn := func() bool {
			app.timelineRev.Get()
			return app.isToolsExpanded(msg)
		}

		sectionCol := ui.Column().Key(fmt.Sprintf("activity-section-%d", msg.ID)).
			Style(s.Width(s.Fill), s.Gap(Space1))

		sectionCol.Children(func() {
			// 1. Sleek horizontal bordered summary bar ("横框").
			summaryRow := ui.Row().Key(fmt.Sprintf("worklog-row-%d", msg.ID)).
				Role(ui.RoleButton).
				Expanded(expandedFn).
				Label(func() string {
					app.timelineRev.Get()
					app.themeRev.Get()
					st := formatActivitySummaryText(app.msgs(), resolveMessageActivity(msg), msg.WorkLogFiles)
					if app.isToolsExpanded(msg) {
						return app.msgs().TimelineActivityCollapseLabel(st)
					}
					return app.msgs().TimelineActivityExpandLabel(st)
				}).
				Focusable().
				KeepFocus().
				TabStop(false).
				Style(
					s.Width(s.Fill),
					s.Padding(Space1+2, SpaceSnug),
					s.Gap(Space2),
					s.Align(s.Center),
					s.Radius(NestedRadius(RadiusCard, Space2)),
					s.Cursor(s.CursorPointer),
					transitionInteractiveColors().attr(),
					s.Dynamic(func() s.Attr {
						app.themeRev.Get()
						spec := app.currentTheme()
						return s.Of(
							s.Background(spec.Tokens.TrayBg),
							s.BorderWidth(1),
							s.BorderColor(spec.Tokens.HairlineBorder),
							s.Hover(s.Background(s.Palette.SurfaceHover), s.BorderWidth(1), s.BorderColor(s.Palette.Accent.Alpha(0.45))),
							s.Pressed(s.Background(spec.Tokens.MenuSelectedBg), s.BorderWidth(1), s.BorderColor(s.Palette.Accent.Alpha(0.6))),
						)
					}),
				)

			summaryRow.OnClick(func() {
				sum := resolveMessageActivity(msg)
				if len(sum.Items) > 0 {
					if app.toolsExpanded == nil {
						app.toolsExpanded = make(map[string]bool)
					}
					fk := msg.toolFoldKey()
					app.toolsExpanded[fk] = !app.toolsExpanded[fk]
					app.notifyTimeline()
				} else {
					app.rightPanelOpen = true
					app.rightTab = rightTabDiff
					app.ensureActiveDiffPatchParsed()
					app.notifyShell()
					app.notifyDiff()
				}
			})

			summaryRow.Children(func() {
				type summaryIconKey struct {
					active       bool
					hasDom       bool
					kind         activityLoaderKind
					themeRev     uint64
					animate      bool
					reduceMotion bool
				}
				ui.DynamicOn(func() summaryIconKey {
					app.timelineRev.Get()
					tRev := app.themeRev.Get()
					sum := resolveMessageActivity(msg)
					anim := app.shouldAnimateThinkingIn(c)
					rm := c.Preferences().ReduceMotion
					if sum.ActiveCount > 0 {
						if domItem, ok := dominantActiveActivityItem(sum); ok {
							return summaryIconKey{
								active:       true,
								hasDom:       true,
								kind:         activityLoaderKindFor(domItem.Category, domItem.Kind, domItem.Name),
								themeRev:     tRev,
								animate:      anim,
								reduceMotion: rm,
							}
						}
						return summaryIconKey{active: true, themeRev: tRev, animate: anim, reduceMotion: rm}
					}
					return summaryIconKey{themeRev: tRev, animate: anim, reduceMotion: rm}
				}, func(k summaryIconKey) {
					spec := app.currentTheme()
					if k.active && k.hasDom {
						loaderAccent := activityLoaderAccentColor(spec, k.kind)
						loaderMuted := spec.UI.TextMuted
						strokeW := GlyphStrokeWeight(spec.Dark)
						var startedAt time.Time
						if domItem, ok := dominantActiveActivityItem(resolveMessageActivity(msg)); ok {
							startedAt = domItem.StartedAt
						}
						ui.Box().Key(fmt.Sprintf("activity-summary-loader-%d", msg.ID)).
							Style(s.Width(14), s.Height(14), s.NoShrink(true)).
							Draw(func(p *ui.Painter, r ui.Rect) {
								slowSummary := !startedAt.IsZero() && !p.Now().IsZero() && p.Now().Sub(startedAt) > thinkingLoaderSlowAfter
								drawActivityLoader(p, r, k.kind, loaderAccent, loaderMuted, strokeW, k.animate, k.reduceMotion, slowSummary)
							})
					} else if k.active {
						ui.Icon(iconWrench).
							Style(s.Width(14), s.Height(14), s.NoShrink(true), s.TextColor(spec.Tokens.StatusWorking))
					} else {
						ui.Icon(iconWrench).
							Style(s.Width(14), s.Height(14), s.NoShrink(true), s.TextColor(s.Palette.TextMuted))
					}
				})

				ui.Text(summaryTextFn).
					Style(s.Font(platformChatFont()), s.FontSize(chatRowFontSize), s.FontFeatures("tnum"), s.SingleLine(true), s.MinWidth(0), s.Grow(1), s.TextColor(s.Palette.Text)).
					TruncateMiddle()

				ui.Show(func() bool {
					app.timelineRev.Get()
					return !app.isToolsExpanded(msg) && resolveMessageActivity(msg).ActiveCount > 0
				}, func() {
					ui.Text(func() string {
						app.timelineRev.Get()
						app.themeRev.Get()
						return app.msgs().TimelineActivityActiveBadge(resolveMessageActivity(msg).ActiveCount)
					}).Key(fmt.Sprintf("activity-active-badge-%d", msg.ID)).
						Style(
							s.FontSize(chatBadgeFontSize),
							s.FontWeight(s.Bold),
							s.FontFeatures("tnum"),
							s.SingleLine(true),
							s.NoShrink(true),
							s.Padding(1, SpaceTight),
							s.Radius(RadiusPill),
							s.Dynamic(func() s.Attr {
								app.themeRev.Get()
								col := app.currentTheme().Tokens.StatusWorking
								return s.Of(s.TextColor(col), s.Background(col.Alpha(0.14)))
							}),
						)
				})

				ui.Show(func() bool {
					app.timelineRev.Get()
					return !app.isToolsExpanded(msg) && resolveMessageActivity(msg).FailedCount > 0
				}, func() {
					ui.Text(func() string {
						app.timelineRev.Get()
						app.themeRev.Get()
						return app.msgs().TimelineActivityFailedBadge(resolveMessageActivity(msg).FailedCount)
					}).Key(fmt.Sprintf("activity-failed-badge-%d", msg.ID)).
						Style(
							s.FontSize(chatBadgeFontSize),
							s.FontWeight(s.Bold),
							s.FontFeatures("tnum"),
							s.SingleLine(true),
							s.NoShrink(true),
							s.Padding(1, SpaceTight),
							s.Radius(RadiusPill),
							s.Dynamic(func() s.Attr {
								app.themeRev.Get()
								col := app.currentTheme().Tokens.StatusFailed
								return s.Of(s.TextColor(col), s.Background(col.Alpha(0.14)))
							}),
						)
				})

				ui.Text(func() string {
					app.timelineRev.Get()
					if app.isToolsExpanded(msg) {
						return "⌄"
					}
					return "›"
				}).Style(s.Font(platformChatFont()), s.FontSize(chatRowFontSize), s.SingleLine(true), s.NoShrink(true), s.TextColor(s.Palette.TextMuted))
			})

			// 2. Subagent chips remain visible while details are folded and toggle ONLY
			// their own inline detail drawer without opening the full tool-use list.
			ui.Show(func() bool {
				app.timelineRev.Get()
				if app.isToolsExpanded(msg) {
					return false
				}
				return resolveMessageActivity(msg).SubagentCount > 0
			}, func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(Space1)).Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Gap(SpaceTight), s.Wrap(true)).Children(func() {
						ui.For(func() []indexedActivityItem {
							app.timelineRev.Get()
							if app.isToolsExpanded(msg) {
								return nil
							}
							sum := resolveMessageActivity(msg)
							if sum.SubagentCount == 0 {
								return nil
							}
							subs := sum.SubagentItems()
							out := make([]indexedActivityItem, len(subs))
							for i, sa := range subs {
								out[i] = indexedActivityItem{idx: i, item: sa}
							}
							return out
						}, func(e indexedActivityItem) string {
							return fmt.Sprintf("%d:%s", e.idx, e.item.ID)
						}, func(e indexedActivityItem) {
							si, sa := e.idx, e.item
							hasDetails := activityItemHasDetails(sa)
							detailKey := activityDetailKey(foldKey, sa.ID)
							saExpandedFn := func() bool {
								app.timelineRev.Get()
								return hasDetails && app.isActivityItemExpanded(detailKey)
							}
							chipLabelFn := func() string {
								app.themeRev.Get()
								return "🤖 " + app.msgs().TimelineSubagentBadge() + " · " + sa.Title
							}
							chip := ui.Row().Key(fmt.Sprintf("subagent-chip-%d-%d", msg.ID, si)).
								Style(
									s.Padding(SpaceHair+1, Space2),
									s.Gap(Space1),
									s.Align(s.Center),
									s.Radius(RadiusPill),
									transitionInteractiveColors().attr(),
									s.Dynamic(func() s.Attr {
										app.themeRev.Get()
										col := app.currentTheme().Tokens.StatusPlan
										bgAlpha := float32(0.14)
										borderAlpha := float32(0.35)
										if saExpandedFn() {
											bgAlpha = 0.22
											borderAlpha = 0.55
										}
										base := s.Of(
											s.Background(col.Alpha(bgAlpha)),
											s.BorderWidth(1),
											s.BorderColor(col.Alpha(borderAlpha)),
										)
										if !hasDetails {
											return base
										}
										return s.Of(
											base,
											s.Hover(s.Background(col.Alpha(0.22)), s.BorderWidth(1), s.BorderColor(col.Alpha(0.55))),
											s.Pressed(s.Background(col.Alpha(0.26)), s.BorderWidth(1), s.BorderColor(col.Alpha(0.65))),
										)
									}),
								)
							if hasDetails {
								chip.Role(ui.RoleButton).
									Expanded(saExpandedFn).
									Label(chipLabelFn).
									Focusable().
									KeepFocus().
									TabStop(false).
									Style(s.Cursor(s.CursorPointer)).
									OnClick(func() {
										if app.activityItemExpanded == nil {
											app.activityItemExpanded = make(map[string]bool)
										}
										app.activityItemExpanded[detailKey] = !app.activityItemExpanded[detailKey]
										app.notifyTimeline()
									})
							}
							chip.Children(func() {
								if sa.Active {
									type subLoaderKey struct {
										themeRev     uint64
										animate      bool
										reduceMotion bool
									}
									ui.DynamicOn(func() subLoaderKey {
										return subLoaderKey{
											themeRev:     app.themeRev.Get(),
											animate:      app.shouldAnimateThinkingIn(c),
											reduceMotion: c.Preferences().ReduceMotion,
										}
									}, func(k subLoaderKey) {
										spec := app.currentTheme()
										subAccent := activityLoaderAccentColor(spec, activityLoaderSubagent)
										subMuted := spec.UI.TextMuted
										strokeW := GlyphStrokeWeight(spec.Dark)
										ui.Box().Key(fmt.Sprintf("subagent-chip-loader-%d-%d", msg.ID, si)).
											Style(s.Width(12), s.Height(12), s.NoShrink(true)).
											Draw(func(p *ui.Painter, r ui.Rect) {
												slowSub := !sa.StartedAt.IsZero() && !p.Now().IsZero() && p.Now().Sub(sa.StartedAt) > thinkingLoaderSlowAfter
												drawSubagentRelayLoader(p, r, subAccent, subMuted, strokeW, k.animate, k.reduceMotion, slowSub)
											})
									})
								}
								ui.Text(chipLabelFn).Style(
									s.Font(platformChatFont()),
									s.FontSize(chatDetailFontSize),
									s.FontWeight(s.Bold),
									s.SingleLine(true),
									s.MinWidth(0),
									s.MaxWidth(220),
									s.TextColor(func() s.Color {
										app.themeRev.Get()
										return app.currentTheme().Tokens.StatusPlan
									}),
								).TruncateMiddle()
								if hasDetails {
									ui.Text(func() string {
										if saExpandedFn() {
											return "▾"
										}
										return "▸"
									}).Style(
										s.FontSize(chatBadgeFontSize),
										s.NoShrink(true),
										s.TextColor(func() s.Color {
											app.themeRev.Get()
											return app.currentTheme().Tokens.StatusPlan
										}),
									)
								}
							})
						})
					})

					// Inline detail drawers for any expanded folded subagent chips.
					ui.For(func() []indexedActivityItem {
						app.timelineRev.Get()
						if app.isToolsExpanded(msg) {
							return nil
						}
						sum := resolveMessageActivity(msg)
						if sum.SubagentCount == 0 {
							return nil
						}
						subs := sum.SubagentItems()
						var expandedSubs []indexedActivityItem
						for i, sa := range subs {
							if activityItemHasDetails(sa) && app.isActivityItemExpanded(activityDetailKey(foldKey, sa.ID)) {
								expandedSubs = append(expandedSubs, indexedActivityItem{idx: i, item: sa})
							}
						}
						return expandedSubs
					}, func(e indexedActivityItem) string {
						return fmt.Sprintf("sub-detail:%d:%s", e.idx, e.item.ID)
					}, func(e indexedActivityItem) {
						app.renderActivityDetailDrawer(app.currentTheme(), msg.ID, 10000+e.idx, e.item)
					})
				})
			})

			// 3. Steady live running row(s) for active calls past dwell.
			ui.For(func() []client.ActivityItem {
				app.timelineRev.Get()
				dwellTick.Get()
				if app.isToolsExpanded(msg) || app.hasToolsExplicitToggle(msg) {
					return nil
				}
				sum := resolveMessageActivity(msg)
				if sum.ActiveCount <= 0 {
					return nil
				}
				liveCandidates := make([]client.ActivityItem, 0, sum.ActiveCount)
				for _, it := range sum.Items {
					if it.Active && it.Category != client.ActivityCategorySubagent {
						liveCandidates = append(liveCandidates, it)
					}
				}
				vis, _ := visibleLiveActivityItems(liveCandidates, c.Now(), app.headless || c.Instant())
				return vis
			}, func(item client.ActivityItem) string {
				return item.ID
			}, func(item client.ActivityItem) {
				app.renderLiveActivityRow(app.currentTheme(), msg, foldKey, item, c.Now(), app.shouldAnimateThinkingIn(c), c.Preferences().ReduceMotion)
			})

			// 4. Expanded deduplicated activity detail panel.
			ui.Show(func() bool {
				app.timelineRev.Get()
				return app.isToolsExpanded(msg) && len(resolveMessageActivity(msg).Items) > 0
			}, func() {
				app.renderExpandedActivityPanel(app.currentTheme(), msg, foldKey, nil)
			})
		})
	})
}

func (app *App) renderLiveActivityRow(
	_ ThemeSpec,
	msg *timelineMessage,
	foldKey string,
	item client.ActivityItem,
	_ time.Time,
	_, _ bool,
) {
	c := ui.Current()
	locText := formatActivityLocation(item)

	liveRow := ui.Row().Key(fmt.Sprintf("activity-live-%d-%s", msg.ID, item.ID)).
		Role(ui.RoleButton).
		Label(func() string {
			app.themeRev.Get()
			return item.Title + " · " + app.msgs().TimelineActivityRunningStatus()
		}).
		Focusable().
		KeepFocus().
		TabStop(false).
		Style(
			s.Width(s.Fill),
			s.Padding(Space1+1, SpaceSnug),
			s.Gap(Space2),
			s.Align(s.Center),
			s.Radius(NestedRadius(RadiusCard, Space2)),
			s.Cursor(s.CursorPointer),
			transitionInlineBanner().attr(),
			s.Dynamic(func() s.Attr {
				app.themeRev.Get()
				spec := app.currentTheme()
				return s.Of(
					s.Background(spec.Tokens.CardBg),
					s.BorderWidth(1),
					s.BorderColor(spec.Tokens.HairlineBorder),
					s.Hover(s.Background(s.Palette.SurfaceHover), s.BorderWidth(1), s.BorderColor(s.Palette.Accent.Alpha(0.45))),
					s.Pressed(s.Background(spec.Tokens.MenuSelectedBg), s.BorderWidth(1), s.BorderColor(s.Palette.Accent.Alpha(0.6))),
				)
			}),
		)

	liveRow.OnClick(func() {
		if app.toolsExpanded == nil {
			app.toolsExpanded = make(map[string]bool)
		}
		if app.activityItemExpanded == nil {
			app.activityItemExpanded = make(map[string]bool)
		}
		app.toolsExpanded[foldKey] = true
		app.activityItemExpanded[activityDetailKey(foldKey, item.ID)] = true
		app.notifyTimeline()
	})

	liveRow.Children(func() {
		ui.Icon(activityItemIcon(item.Category)).
			Style(s.Width(13), s.Height(13), s.NoShrink(true), s.TextColor(s.Palette.TextMuted))

		kind := activityLoaderKindFor(item.Category, item.Kind, item.Name)
		type liveLoaderKey struct {
			themeRev     uint64
			animate      bool
			reduceMotion bool
		}
		ui.DynamicOn(func() liveLoaderKey {
			return liveLoaderKey{
				themeRev:     app.themeRev.Get(),
				animate:      app.shouldAnimateThinkingIn(c),
				reduceMotion: c.Preferences().ReduceMotion,
			}
		}, func(k liveLoaderKey) {
			spec := app.currentTheme()
			loaderAccent := activityLoaderAccentColor(spec, kind)
			loaderMuted := spec.UI.TextMuted
			strokeW := GlyphStrokeWeight(spec.Dark)
			ui.Box().Key(fmt.Sprintf("activity-live-loader-%d-%s", msg.ID, item.ID)).
				Style(s.Width(12), s.Height(12), s.NoShrink(true)).
				Draw(func(p *ui.Painter, r ui.Rect) {
					slowLoader := !item.StartedAt.IsZero() && !p.Now().IsZero() && p.Now().Sub(item.StartedAt) > thinkingLoaderSlowAfter
					drawActivityLoader(p, r, kind, loaderAccent, loaderMuted, strokeW, k.animate, k.reduceMotion, slowLoader)
				})
		})

		ui.Text(item.Title).
			Style(s.Font(platformChatFont()), s.FontSize(chatRowFontSize), s.SingleLine(true), s.MinWidth(0), s.Grow(1), s.TextColor(s.Palette.Text)).
			TruncateMiddle()

		if locText != "" {
			ui.Text(locText).
				Style(s.FontSize(chatDetailFontSize), s.SingleLine(true), s.MaxWidth(130), s.MinWidth(0), s.TextColor(s.Palette.TextMuted)).
				TruncateMiddle()
		}

		ui.Text(func() string {
			app.themeRev.Get()
			return app.msgs().TimelineActivityRunningStatus()
		}).Style(
			s.FontSize(chatDetailFontSize),
			s.SingleLine(true),
			s.NoShrink(true),
			s.TextColor(func() s.Color {
				app.themeRev.Get()
				return app.currentTheme().Tokens.StatusWorking
			}),
		)
	})
}

func (app *App) renderExpandedActivityPanel(
	_ ThemeSpec,
	msg *timelineMessage,
	foldKey string,
	_ []client.ActivityItem,
) {
	c := ui.Current()

	ui.Column().Key(fmt.Sprintf("tools-body-%d", msg.ID)).
		Style(
			s.Width(s.Fill),
			s.Padding(SpaceTight, Space2),
			s.Gap(Space1),
			s.Radius(NestedRadius(RadiusCard, Space2)),
			transitionDisclosureBody().attr(),
			s.Dynamic(func() s.Attr {
				app.themeRev.Get()
				spec := app.currentTheme()
				return s.Of(
					s.Background(spec.Tokens.CardBg),
					s.BorderWidth(1),
					s.BorderColor(spec.Tokens.HairlineBorder),
				)
			}),
		).
		Children(func() {
			ui.For(func() []indexedActivityItem {
				app.timelineRev.Get()
				items := resolveMessageActivity(msg).Items
				out := make([]indexedActivityItem, len(items))
				for i, it := range items {
					out[i] = indexedActivityItem{idx: i, item: it}
				}
				return out
			}, func(e indexedActivityItem) string {
				return fmt.Sprintf("%d:%s", e.idx, e.item.ID)
			}, func(e indexedActivityItem) {
				idx, item := e.idx, e.item
				hasDetails := activityItemHasDetails(item)
				detailKey := activityDetailKey(foldKey, item.ID)
				itemExpandedFn := func() bool {
					app.timelineRev.Get()
					return hasDetails && app.isActivityItemExpanded(detailKey)
				}

				if item.Category == client.ActivityCategorySubagent {
					subRow := ui.Row().Key(fmt.Sprintf("tc-item-%d-%d", msg.ID, idx)).
						Style(
							s.Width(s.Fill),
							s.Padding(Space1, Space2),
							s.Gap(SpaceTight),
							s.Align(s.Center),
							s.Radius(NestedRadius(RadiusCard, Space2)),
							s.Dynamic(func() s.Attr {
								app.themeRev.Get()
								col := app.currentTheme().Tokens.StatusPlan
								return s.Of(
									s.Background(col.Alpha(0.12)),
									s.BorderWidth(1),
									s.BorderColor(col.Alpha(0.30)),
								)
							}),
						)
					if hasDetails {
						subRow.Role(ui.RoleButton).
							Expanded(itemExpandedFn).
							Label(item.Title).
							Focusable().
							KeepFocus().
							TabStop(false).
							Style(s.Cursor(s.CursorPointer)).
							OnClick(func() {
								if app.activityItemExpanded == nil {
									app.activityItemExpanded = make(map[string]bool)
								}
								app.activityItemExpanded[detailKey] = !app.activityItemExpanded[detailKey]
								app.notifyTimeline()
							})
					}
					subRow.Children(func() {
						if hasDetails {
							ui.Text(func() string {
								if itemExpandedFn() {
									return "▾"
								}
								return "▸"
							}).Style(
								s.FontSize(chatBadgeFontSize),
								s.NoShrink(true),
								s.TextColor(func() s.Color {
									app.themeRev.Get()
									return app.currentTheme().Tokens.StatusPlan
								}),
							)
						}
						if item.Active {
							type itemLoaderKey struct {
								themeRev     uint64
								animate      bool
								reduceMotion bool
							}
							ui.DynamicOn(func() itemLoaderKey {
								return itemLoaderKey{
									themeRev:     app.themeRev.Get(),
									animate:      app.shouldAnimateThinkingIn(c),
									reduceMotion: c.Preferences().ReduceMotion,
								}
							}, func(k itemLoaderKey) {
								spec := app.currentTheme()
								subAccent := activityLoaderAccentColor(spec, activityLoaderSubagent)
								subMuted := spec.UI.TextMuted
								strokeW := GlyphStrokeWeight(spec.Dark)
								ui.Box().Key(fmt.Sprintf("tc-subagent-loader-%d-%d", msg.ID, idx)).
									Style(s.Width(12), s.Height(12), s.NoShrink(true)).
									Draw(func(p *ui.Painter, r ui.Rect) {
										slowItem := !item.StartedAt.IsZero() && !p.Now().IsZero() && p.Now().Sub(item.StartedAt) > thinkingLoaderSlowAfter
										drawSubagentRelayLoader(p, r, subAccent, subMuted, strokeW, k.animate, k.reduceMotion, slowItem)
									})
							})
						}
						ui.Text(func() string {
							app.themeRev.Get()
							return "🤖 " + app.msgs().TimelineSubagentBadge()
						}).Style(
							s.FontSize(chatBadgeFontSize),
							s.FontWeight(s.Bold),
							s.SingleLine(true),
							s.NoShrink(true),
							s.TextColor(func() s.Color {
								app.themeRev.Get()
								return app.currentTheme().Tokens.StatusPlan
							}),
						)
						ui.Text(item.Title).
							Style(s.Font(platformChatFont()), s.FontSize(chatRowFontSize), s.SingleLine(true), s.MinWidth(0), s.Grow(1), s.TextColor(s.Palette.Text)).
							TruncateMiddle()

						if item.Active {
							ui.Text(func() string {
								app.themeRev.Get()
								return app.msgs().ToolCallRunning()
							}).Style(
								s.FontSize(chatBadgeFontSize),
								s.FontWeight(s.Bold),
								s.SingleLine(true),
								s.NoShrink(true),
								s.Padding(1, 5),
								s.Radius(RadiusSM),
								s.Dynamic(func() s.Attr {
									app.themeRev.Get()
									statusCol := app.currentTheme().Tokens.StatusWorking
									return s.Of(s.TextColor(statusCol), s.Background(statusCol.Alpha(0.14)))
								}),
							)
						}
					})
					ui.Show(itemExpandedFn, func() {
						app.renderActivityDetailDrawer(app.currentTheme(), msg.ID, idx, item)
					})
					return
				}

				locText := formatActivityLocation(item)
				durText := formatActivityDuration(item.DurationMs)

				row := ui.Row().Key(fmt.Sprintf("tc-item-%d-%d", msg.ID, idx)).
					Style(
						s.Width(s.Fill),
						s.Padding(Space1, SpaceTight),
						s.Gap(SpaceTight),
						s.Align(s.Center),
						s.Radius(RadiusSM),
						transitionInteractiveColors().attr(),
					)
				if hasDetails {
					row.Role(ui.RoleButton).
						Expanded(itemExpandedFn).
						Label(item.Title).
						Focusable().
						KeepFocus().
						TabStop(false).
						Style(
							s.Cursor(s.CursorPointer),
							s.Dynamic(func() s.Attr {
								app.themeRev.Get()
								spec := app.currentTheme()
								return s.Of(
									s.Hover(s.Background(s.Palette.SurfaceHover)),
									s.Pressed(s.Background(spec.Tokens.MenuSelectedBg)),
								)
							}),
						).
						OnClick(func() {
							if app.activityItemExpanded == nil {
								app.activityItemExpanded = make(map[string]bool)
							}
							app.activityItemExpanded[detailKey] = !app.activityItemExpanded[detailKey]
							app.notifyTimeline()
						})
				}

				row.Children(func() {
					if hasDetails {
						ui.Text(func() string {
							if itemExpandedFn() {
								return "▾"
							}
							return "▸"
						}).Style(s.FontSize(chatBadgeFontSize), s.SingleLine(true), s.NoShrink(true), s.TextColor(s.Palette.TextMuted))
					}

					if item.Active {
						kind := activityLoaderKindFor(item.Category, item.Kind, item.Name)
						type itemLoaderKey struct {
							themeRev     uint64
							animate      bool
							reduceMotion bool
						}
						ui.DynamicOn(func() itemLoaderKey {
							return itemLoaderKey{
								themeRev:     app.themeRev.Get(),
								animate:      app.shouldAnimateThinkingIn(c),
								reduceMotion: c.Preferences().ReduceMotion,
							}
						}, func(k itemLoaderKey) {
							spec := app.currentTheme()
							loaderAccent := activityLoaderAccentColor(spec, kind)
							loaderMuted := spec.UI.TextMuted
							strokeW := GlyphStrokeWeight(spec.Dark)
							ui.Box().Key(fmt.Sprintf("tc-item-loader-%d-%d", msg.ID, idx)).
								Style(s.Width(13), s.Height(13), s.NoShrink(true)).
								Draw(func(p *ui.Painter, r ui.Rect) {
									slowItem := !item.StartedAt.IsZero() && !p.Now().IsZero() && p.Now().Sub(item.StartedAt) > thinkingLoaderSlowAfter
									drawActivityLoader(p, r, kind, loaderAccent, loaderMuted, strokeW, k.animate, k.reduceMotion, slowItem)
								})
						})
					} else {
						ui.Icon(activityItemIcon(item.Category)).
							Style(s.Width(13), s.Height(13), s.NoShrink(true), s.TextColor(s.Palette.TextMuted))
					}

					ui.Text(item.Title).
						Style(s.Font(platformChatFont()), s.FontSize(chatRowFontSize), s.SingleLine(true), s.MinWidth(0), s.Grow(1), s.TextColor(s.Palette.Text)).
						TruncateMiddle()

					if locText != "" {
						ui.Text(locText).
							Style(s.FontSize(chatDetailFontSize), s.SingleLine(true), s.MaxWidth(130), s.MinWidth(0), s.TextColor(s.Palette.TextMuted)).
							TruncateMiddle()
					}

					if item.Additions > 0 || item.Deletions > 0 {
						ui.Row().Style(s.Gap(Space1), s.Align(s.Center), s.NoShrink(true)).Children(func() {
							if item.Additions > 0 {
								ui.Textf("+%d", item.Additions).
									Style(
										s.FontSize(chatBadgeFontSize),
										s.FontFeatures("tnum"),
										s.SingleLine(true),
										s.TextColor(func() s.Color {
											app.themeRev.Get()
											return app.currentTheme().BadgeAddition
										}),
									)
							}
							if item.Deletions > 0 {
								ui.Textf("-%d", item.Deletions).
									Style(
										s.FontSize(chatBadgeFontSize),
										s.FontFeatures("tnum"),
										s.SingleLine(true),
										s.TextColor(func() s.Color {
											app.themeRev.Get()
											return app.currentTheme().BadgeDeletion
										}),
									)
							}
						})
					}

					if durText != "" {
						ui.Text(durText).
							Style(s.FontSize(chatBadgeFontSize), s.FontFeatures("tnum"), s.SingleLine(true), s.NoShrink(true), s.TextColor(s.Palette.TextMuted))
					}

					ui.Text(func() string {
						app.themeRev.Get()
						lbl, _ := activityItemStatusBadge(app.msgs(), app.currentTheme(), item.Status)
						return lbl
					}).Style(
						s.FontSize(chatBadgeFontSize),
						s.FontWeight(s.Bold),
						s.SingleLine(true),
						s.NoShrink(true),
						s.Padding(1, 5),
						s.Radius(RadiusSM),
						s.Dynamic(func() s.Attr {
							app.themeRev.Get()
							_, statusCol := activityItemStatusBadge(app.msgs(), app.currentTheme(), item.Status)
							return s.Of(s.TextColor(statusCol), s.Background(statusCol.Alpha(0.14)))
						}),
					)
				})

				ui.Show(itemExpandedFn, func() {
					app.renderActivityDetailDrawer(app.currentTheme(), msg.ID, idx, item)
				})
			})
		})
}

func (app *App) renderActivityDetailDrawer(
	_ ThemeSpec,
	msgID, idx int,
	item client.ActivityItem,
) {
	c := ui.Current()
	copyTarget := fmt.Sprintf("activity-detail-%d-%d", msgID, idx)
	isCopiedFn := func() bool {
		app.overlayRev.Get()
		return app.pairCopyTarget == copyTarget && c.Now().Before(app.pairCopyUntil)
	}

	cardSurfaceStyle := s.Dynamic(func() s.Attr {
		app.themeRev.Get()
		spec := app.currentTheme()
		return s.Of(
			s.Background(spec.Tokens.CardBg),
			s.BorderWidth(1),
			s.BorderColor(spec.Tokens.HairlineBorder),
		)
	})

	ui.Column().Key(fmt.Sprintf("tc-detail-%d-%d", msgID, idx)).
		Style(
			s.Width(s.Fill),
			s.Margin(0, 0, SpaceHair, Space4),
			s.Padding(SpaceTight, Space2),
			s.Gap(Space1),
			s.Radius(RadiusSM),
			transitionDisclosureBody().attr(),
			s.Dynamic(func() s.Attr {
				app.themeRev.Get()
				spec := app.currentTheme()
				return s.Of(
					s.Background(spec.Tokens.TrayBg),
					s.BorderWidth(1),
					s.BorderColor(spec.Tokens.HairlineBorder),
				)
			}),
		).
		Children(func() {
			copyLabelFn := func() string {
				app.themeRev.Get()
				if isCopiedFn() {
					return app.msgs().TimelineActivityCopiedDetail()
				}
				return app.msgs().TimelineActivityCopyDetail()
			}

			ui.Row().Key(fmt.Sprintf("tc-detail-hdr-%d-%d", msgID, idx)).
				Style(s.Width(s.Fill), s.Gap(Space2), s.Align(s.Center)).
				Children(func() {
					if name := strings.TrimSpace(item.Name); name != "" && !strings.EqualFold(name, strings.TrimSpace(item.Title)) {
						ui.Text(name).
							Style(
								s.FontSize(chatBadgeFontSize),
								s.FontWeight(s.Bold),
								s.SingleLine(true),
								s.MinWidth(0),
								s.MaxWidth(160),
								s.TextColor(s.Palette.TextMuted),
								s.Padding(1, SpaceTight),
								s.Radius(RadiusSM),
								cardSurfaceStyle,
							).TruncateMiddle()
					}
					ui.Spacer()
					copyBtn := ui.ButtonBase().Key(fmt.Sprintf("btn-tc-copy-%d-%d", msgID, idx)).
						Role(ui.RoleButton).
						Group().
						Label(copyLabelFn).
						KeepFocus().
						TabStop(false).
						Style(
							s.NoShrink(true),
							s.Padding(SpaceHair, SpaceTight),
							s.Radius(RadiusSM),
							s.Cursor(s.CursorPointer),
							transitionInteractiveColors().attr(),
							s.Dynamic(func() s.Attr {
								app.themeRev.Get()
								copied := isCopiedFn()
								spec := app.currentTheme()
								if copied {
									return s.Of(
										s.Background(spec.Tokens.StatusDone.Alpha(0.14)),
										s.BorderWidth(1),
										s.BorderColor(spec.Tokens.StatusDone.Alpha(0.35)),
									)
								}
								return s.Of(
									s.Background(spec.Tokens.CardBg),
									s.BorderWidth(1),
									s.BorderColor(spec.Tokens.HairlineBorder),
									s.Hover(s.Background(s.Palette.SurfaceHover), s.BorderWidth(1), s.BorderColor(spec.Tokens.HairlineBorder)),
									s.Pressed(s.Background(spec.Tokens.MenuSelectedBg), s.BorderWidth(1), s.BorderColor(spec.Tokens.HairlineBorder)),
								)
							}),
						)
					copyBtn.OnClick(func() {
						if copyText := formatActivityDetailCopyText(app.msgs(), item); copyText != "" {
							app.writeClipboardText(copyText)
							app.markCopiedFeedback(copyTarget)
						}
					})
					copyBtn.Children(func() {
						ui.Text(copyLabelFn).
							Style(
								s.FontSize(chatBadgeFontSize),
								s.FontWeight(s.Bold),
								s.SingleLine(true),
								s.Dynamic(func() s.Attr {
									app.themeRev.Get()
									if isCopiedFn() {
										return s.TextColor(app.currentTheme().Tokens.StatusDone)
									}
									return s.Of(
										s.TextColor(s.Palette.TextMuted),
										s.GroupHover(s.TextColor(s.Palette.Text)),
										s.GroupPressed(s.TextColor(s.Palette.Text)),
									)
								}),
							)
					})
				})

			if cmd := strings.TrimSpace(item.Command); cmd != "" {
				ui.Column().Style(s.Width(s.Fill), s.Gap(SpaceHair)).Children(func() {
					ui.Text(func() string {
						app.themeRev.Get()
						return app.msgs().TimelineActivityDetailCommand()
					}).Style(s.FontSize(chatBadgeFontSize), s.FontWeight(s.Bold), s.TextColor(s.Palette.TextMuted))
					ui.Text(cmd).
						Selectable().
						Style(s.FontSize(chatDetailFontSize), s.TextColor(s.Palette.Text))
				})
			}

			if summary := strings.TrimSpace(item.Summary); summary != "" {
				ui.Text(summary).
					Selectable().
					Style(s.Font(platformChatFont()), s.FontSize(chatDetailFontSize), s.TextColor(s.Palette.TextMuted))
			}

			if files := formatActivityFileEntries(item); len(files) > 0 {
				ui.Column().Style(s.Width(s.Fill), s.Gap(SpaceHair)).Children(func() {
					ui.Text(func() string {
						app.themeRev.Get()
						return app.msgs().TimelineActivityDetailFiles()
					}).Style(s.FontSize(chatBadgeFontSize), s.FontWeight(s.Bold), s.TextColor(s.Palette.TextMuted))
					ui.Row().Style(s.Width(s.Fill), s.Gap(Space1), s.Wrap(true)).Children(func() {
						for fi, f := range files {
							ui.Text(f.label).
								Key(fmt.Sprintf("tc-file-%d-%d-%d", msgID, idx, fi)).
								Style(
									s.FontSize(chatDetailFontSize),
									s.SingleLine(true),
									s.MinWidth(0),
									s.MaxWidth(220),
									s.TextColor(s.Palette.Text),
									s.Padding(1, SpaceTight),
									s.Radius(RadiusSM),
									cardSurfaceStyle,
								).TruncateMiddle().
								Tooltip(f.tooltip)
						}
					})
				})
			}

			if inputText := strings.TrimSpace(item.InputText); inputText != "" && strings.TrimSpace(item.Command) == "" {
				ui.Column().Style(s.Width(s.Fill), s.Gap(SpaceHair)).Children(func() {
					ui.Text(func() string {
						app.themeRev.Get()
						return app.msgs().TimelineActivityDetailInput()
					}).Style(s.FontSize(chatBadgeFontSize), s.FontWeight(s.Bold), s.TextColor(s.Palette.TextMuted))
					ui.ScrollView().Key(fmt.Sprintf("tc-input-scroll-%d-%d", msgID, idx)).
						Style(
							s.Width(s.Fill),
							s.MaxHeight(140),
							s.Padding(Space1, SpaceTight),
							s.Radius(RadiusSM),
							cardSurfaceStyle,
						).
						Children(func() {
							ui.Text(inputText).
								Selectable().
								Style(s.FontSize(chatDetailFontSize), s.TextColor(s.Palette.Text))
						})
				})
			}

			if output := strings.TrimSpace(item.Output); output != "" {
				preview, truncated, shownChars := truncateActivityOutput(output, activityOutputPreviewMaxRunes)
				ui.Column().Style(s.Width(s.Fill), s.Gap(SpaceHair)).Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Gap(Space1), s.Align(s.Center), s.Wrap(true)).Children(func() {
						ui.Text(func() string {
							app.themeRev.Get()
							return app.msgs().TimelineActivityDetailOutput()
						}).Style(s.FontSize(chatBadgeFontSize), s.FontWeight(s.Bold), s.TextColor(s.Palette.TextMuted))
						if truncated {
							ui.Text(func() string {
								app.themeRev.Get()
								return app.msgs().TimelineActivityOutputTruncated(shownChars)
							}).Style(s.FontSize(chatBadgeFontSize), s.TextColor(s.Palette.TextMuted))
						}
					})
					ui.ScrollView().Key(fmt.Sprintf("tc-output-scroll-%d-%d", msgID, idx)).
						Style(
							s.Width(s.Fill),
							s.MaxHeight(140),
							s.Padding(Space1, SpaceTight),
							s.Radius(RadiusSM),
							cardSurfaceStyle,
						).
						Children(func() {
							ui.Text(preview).
								Selectable().
								Style(s.FontSize(chatDetailFontSize), s.TextColor(s.Palette.Text))
						})
				})
			}
		})
}
