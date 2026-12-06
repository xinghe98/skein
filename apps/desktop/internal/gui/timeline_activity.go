package gui

import (
	"fmt"
	"path"
	"strings"
	"time"
	"unicode/utf8"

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

// formatActivitySummaryText formats the Orca-style activity summary across the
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

func activityItemStatusBadge(m locales.Messages, spec ThemeSpec, status string) (string, ui.Color) {
	switch client.NormalizeActivityStatus(status) {
	case "done":
		return m.ToolCallDone(), spec.Tokens.StatusDone
	case "failed":
		return m.ToolCallFailed(), spec.Tokens.StatusFailed
	default:
		return m.ToolCallRunning(), spec.Tokens.StatusWorking
	}
}

// renderTimelineActivitySection renders the Orca-style horizontal bordered
// activity summary bar ("横框"), steady anti-flicker live running rows,
// Zeron subagent chips, and click-to-expand detail panel for an assistant turn.
func (app *App) renderTimelineActivitySection(c *ui.Context, spec ThemeSpec, msg *timelineMessage) {
	if msg == nil {
		return
	}
	sum := resolveMessageActivity(msg)
	hasChildItems := len(sum.Items) > 0
	if !hasChildItems && strings.TrimSpace(msg.WorkLogFiles) == "" {
		return
	}

	t := c.Theme()
	m := app.msgs()
	now := c.Now()
	instant := app.headless || c.Instant()
	animate := app.shouldAnimateThinking(c)
	reduceMotion := c.Preferences().ReduceMotion
	expanded := app.isToolsExpanded(msg)
	foldKey := msg.toolFoldKey()

	summaryText := formatActivitySummaryText(m, sum, msg.WorkLogFiles)
	if summaryText == "" {
		return
	}
	toggleLabel := m.TimelineActivityExpandLabel(summaryText)
	if expanded {
		toggleLabel = m.TimelineActivityCollapseLabel(summaryText)
	}

	// Precompute visible live active rows (excluding subagents, which surface as chips).
	var visibleActive []client.ActivityItem
	var nextWakeup time.Duration
	if !expanded && !app.hasToolsExplicitToggle(msg) && sum.ActiveCount > 0 {
		liveCandidates := make([]client.ActivityItem, 0, sum.ActiveCount)
		for _, it := range sum.Items {
			if it.Active && it.Category != client.ActivityCategorySubagent {
				liveCandidates = append(liveCandidates, it)
			}
		}
		visibleActive, nextWakeup = visibleLiveActivityItems(liveCandidates, now, instant)
	}

	sectionCol := ui.Column(c.Key(fmt.Sprintf("activity-section-%d", msg.ID))).
		FillWidth().
		Gap(Space1)
	if nextWakeup > 0 && !instant {
		wakeup := nextWakeup
		sectionCol.Draw(func(p *ui.Painter, _ ui.Rect) {
			p.After(wakeup)
		})
	}

	sectionCol.Children(func() {
		// 1. Sleek horizontal bordered summary bar ("横框").
		summaryRow := ui.Row(c.Key(fmt.Sprintf("worklog-row-%d", msg.ID))).
			Role(ui.RoleButton).
			Expanded(expanded).
			Label(toggleLabel).
			Focusable().
			KeepFocus().
			TabStop(false).
			FillWidth().
			Padding(Space1+2, SpaceSnug).
			Gap(Space2).
			AlignItems(ui.Center).
			Radius(NestedRadius(RadiusCard, Space2)).
			Cursor(ui.CursorPointer).
			Transition(transitionInteractiveColors())
		switch {
		case summaryRow.Pressed():
			summaryRow.Background(spec.Tokens.MenuSelectedBg).Border(1, t.Accent.Alpha(0.6))
		case summaryRow.Hovered():
			summaryRow.Background(t.SurfaceHover).Border(1, t.Accent.Alpha(0.45))
		default:
			summaryRow.Background(spec.Tokens.TrayBg).Border(1, spec.Tokens.HairlineBorder)
		}
		if summaryRow.Clicked() {
			if hasChildItems {
				if app.toolsExpanded == nil {
					app.toolsExpanded = make(map[string]bool)
				}
				app.toolsExpanded[foldKey] = !expanded
			} else {
				app.rightPanelOpen = true
				app.rightTab = rightTabDiff
			}
		}
		summaryRow.Children(func() {
			if sum.ActiveCount > 0 {
				if domItem, ok := dominantActiveActivityItem(sum); ok {
					kind := activityLoaderKindFor(domItem.Category, domItem.Kind, domItem.Name)
					loaderAccent := activityLoaderAccentColor(spec, kind)
					loaderMuted := t.TextMuted
					strokeW := GlyphStrokeWeight(spec.Dark)
					slowSummary := !domItem.StartedAt.IsZero() && !now.IsZero() && now.Sub(domItem.StartedAt) > thinkingLoaderSlowAfter
					ui.Box(c.Key(fmt.Sprintf("activity-summary-loader-%d", msg.ID))).
						Size(14, 14).
						Shrink(0).
						Draw(func(p *ui.Painter, r ui.Rect) {
							drawActivityLoader(p, r, kind, loaderAccent, loaderMuted, strokeW, animate, reduceMotion, slowSummary)
						})
				} else {
					ui.Icon(c, iconWrench).
						Size(14, 14).
						Shrink(0).
						TextColor(spec.Tokens.StatusWorking)
				}
			} else {
				ui.Icon(c, iconWrench).
					Size(14, 14).
					Shrink(0).
					TextColor(t.TextMuted)
			}

			ui.Text(c, summaryText).
				FontSize(12).
				FontFeatures("tnum").
				SingleLine().
				TruncateMiddle().
				MinWidth(0).
				Grow(1).
				TextColor(t.Text)

			if !expanded {
				if sum.ActiveCount > 0 {
					ui.Text(c.Key(fmt.Sprintf("activity-active-badge-%d", msg.ID)), m.TimelineActivityActiveBadge(sum.ActiveCount)).
						FontSize(10).
						Bold().
						FontFeatures("tnum").
						SingleLine().
						Shrink(0).
						TextColor(spec.Tokens.StatusWorking).
						Background(spec.Tokens.StatusWorking.Alpha(0.14)).
						Padding(1, SpaceTight).
						Radius(RadiusPill)
				}
				if sum.FailedCount > 0 {
					ui.Text(c.Key(fmt.Sprintf("activity-failed-badge-%d", msg.ID)), m.TimelineActivityFailedBadge(sum.FailedCount)).
						FontSize(10).
						Bold().
						FontFeatures("tnum").
						SingleLine().
						Shrink(0).
						TextColor(spec.Tokens.StatusFailed).
						Background(spec.Tokens.StatusFailed.Alpha(0.14)).
						Padding(1, SpaceTight).
						Radius(RadiusPill)
				}
			}

			chevron := "›"
			if expanded {
				chevron = "⌄"
			}
			ui.Text(c, chevron).
				FontSize(12).
				SingleLine().
				Shrink(0).
				TextColor(t.TextMuted)
		})

		// 2. Zeron subagent chips remain visible while details are folded.
		subagents := sum.SubagentItems()
		if len(subagents) > 0 && !expanded {
			strokeW := GlyphStrokeWeight(spec.Dark)
			ui.Row(c).FillWidth().Gap(SpaceTight).Wrap().Children(func() {
				for si, sa := range subagents {
					si, sa := si, sa
					slowSub := !sa.StartedAt.IsZero() && !now.IsZero() && now.Sub(sa.StartedAt) > thinkingLoaderSlowAfter
					ui.Row(c.Key(fmt.Sprintf("subagent-chip-%d-%d", msg.ID, si))).
						Padding(SpaceHair+1, Space2).
						Gap(Space1).
						AlignItems(ui.Center).
						Background(spec.Tokens.StatusPlan.Alpha(0.14)).
						Border(1, spec.Tokens.StatusPlan.Alpha(0.35)).
						Radius(RadiusPill).
						Children(func() {
							if sa.Active {
								subAccent := activityLoaderAccentColor(spec, activityLoaderSubagent)
								subMuted := t.TextMuted
								ui.Box(c.Key(fmt.Sprintf("subagent-chip-loader-%d-%d", msg.ID, si))).
									Size(12, 12).
									Shrink(0).
									Draw(func(p *ui.Painter, r ui.Rect) {
										drawSubagentRelayLoader(p, r, subAccent, subMuted, strokeW, animate, reduceMotion, slowSub)
									})
							}
							ui.Text(c, "🤖 "+m.TimelineSubagentBadge()+" · "+sa.Title).
								FontSize(11).
								Bold().
								SingleLine().
								MinWidth(0).
								TruncateMiddle().
								MaxWidth(220).
								TextColor(spec.Tokens.StatusPlan)
						})
				}
			})
		}

		// 3. Steady Orca-style live running row(s) for active calls past dwell.
		if len(visibleActive) > 0 {
			for _, item := range visibleActive {
				item := item
				app.renderLiveActivityRow(c, spec, msg, foldKey, item, now, animate, reduceMotion)
			}
		}

		// 4. Expanded deduplicated activity detail panel.
		if expanded && hasChildItems {
			app.renderExpandedActivityPanel(c, spec, msg, foldKey, sum.Items)
		}
	})
}

func (app *App) renderLiveActivityRow(
	c *ui.Context,
	spec ThemeSpec,
	msg *timelineMessage,
	foldKey string,
	item client.ActivityItem,
	now time.Time,
	animate, reduceMotion bool,
) {
	t := c.Theme()
	m := app.msgs()
	runningText := m.TimelineActivityRunningStatus()
	locText := formatActivityLocation(item)
	slowLoader := !item.StartedAt.IsZero() && !now.IsZero() && now.Sub(item.StartedAt) > thinkingLoaderSlowAfter

	liveRow := ui.Row(c.Key(fmt.Sprintf("activity-live-%d-%s", msg.ID, item.ID))).
		Role(ui.RoleButton).
		Label(item.Title + " · " + runningText).
		Focusable().
		KeepFocus().
		TabStop(false).
		FillWidth().
		Padding(Space1+1, SpaceSnug).
		Gap(Space2).
		AlignItems(ui.Center).
		Radius(NestedRadius(RadiusCard, Space2)).
		Cursor(ui.CursorPointer).
		Transition(transitionInlineBanner())
	switch {
	case liveRow.Pressed():
		liveRow.Background(spec.Tokens.MenuSelectedBg).Border(1, t.Accent.Alpha(0.6))
	case liveRow.Hovered():
		liveRow.Background(t.SurfaceHover).Border(1, t.Accent.Alpha(0.45))
	default:
		liveRow.Background(spec.Tokens.CardBg).Border(1, spec.Tokens.HairlineBorder)
	}
	if liveRow.Clicked() {
		if app.toolsExpanded == nil {
			app.toolsExpanded = make(map[string]bool)
		}
		if app.activityItemExpanded == nil {
			app.activityItemExpanded = make(map[string]bool)
		}
		app.toolsExpanded[foldKey] = true
		app.activityItemExpanded[activityDetailKey(foldKey, item.ID)] = true
	}

	liveRow.Children(func() {
		ui.Icon(c, activityItemIcon(item.Category)).
			Size(13, 13).
			Shrink(0).
			TextColor(t.TextMuted)

		kind := activityLoaderKindFor(item.Category, item.Kind, item.Name)
		loaderAccent := activityLoaderAccentColor(spec, kind)
		loaderMuted := t.TextMuted
		strokeW := GlyphStrokeWeight(spec.Dark)
		ui.Box(c.Key(fmt.Sprintf("activity-live-loader-%d-%s", msg.ID, item.ID))).
			Size(12, 12).
			Shrink(0).
			Draw(func(p *ui.Painter, r ui.Rect) {
				drawActivityLoader(p, r, kind, loaderAccent, loaderMuted, strokeW, animate, reduceMotion, slowLoader)
			})

		ui.Text(c, item.Title).
			FontSize(12).
			SingleLine().
			TruncateMiddle().
			MinWidth(0).
			Grow(1).
			TextColor(t.Text)

		if locText != "" {
			ui.Text(c, locText).
				FontSize(11).
				SingleLine().
				MaxWidth(130).
				TruncateMiddle().
				MinWidth(0).
				TextColor(t.TextMuted)
		}

		ui.Text(c, runningText).
			FontSize(11).
			SingleLine().
			Shrink(0).
			TextColor(spec.Tokens.StatusWorking)
	})
}

func (app *App) renderExpandedActivityPanel(
	c *ui.Context,
	spec ThemeSpec,
	msg *timelineMessage,
	foldKey string,
	items []client.ActivityItem,
) {
	t := c.Theme()
	m := app.msgs()
	animate := app.shouldAnimateThinking(c)
	reduceMotion := c.Preferences().ReduceMotion
	now := c.Now()
	strokeW := GlyphStrokeWeight(spec.Dark)

	ui.Column(c.Key(fmt.Sprintf("tools-body-%d", msg.ID))).
		FillWidth().
		Padding(SpaceTight, Space2).
		Gap(Space1).
		Background(spec.Tokens.CardBg).
		Border(1, spec.Tokens.HairlineBorder).
		Radius(NestedRadius(RadiusCard, Space2)).
		Transition(transitionDisclosureBody()).
		Children(func() {
			for idx, item := range items {
				idx, item := idx, item
				hasDetails := activityItemHasDetails(item)
				detailKey := activityDetailKey(foldKey, item.ID)
				itemExpanded := hasDetails && app.isActivityItemExpanded(detailKey)
				slowItem := !item.StartedAt.IsZero() && !now.IsZero() && now.Sub(item.StartedAt) > thinkingLoaderSlowAfter

				if item.Category == client.ActivityCategorySubagent {
					subRow := ui.Row(c.Key(fmt.Sprintf("tc-item-%d-%d", msg.ID, idx))).
						FillWidth().
						Padding(Space1, Space2).
						Gap(SpaceTight).
						AlignItems(ui.Center).
						Background(spec.Tokens.StatusPlan.Alpha(0.12)).
						Border(1, spec.Tokens.StatusPlan.Alpha(0.30)).
						Radius(NestedRadius(RadiusCard, Space2))
					if hasDetails {
						subRow.Role(ui.RoleButton).
							Expanded(itemExpanded).
							Label(item.Title).
							Focusable().
							KeepFocus().
							TabStop(false).
							Cursor(ui.CursorPointer)
						if subRow.Clicked() {
							if app.activityItemExpanded == nil {
								app.activityItemExpanded = make(map[string]bool)
							}
							app.activityItemExpanded[detailKey] = !itemExpanded
						}
					}
					subRow.Children(func() {
						if hasDetails {
							chev := "▸"
							if itemExpanded {
								chev = "▾"
							}
							ui.Text(c, chev).FontSize(10).Shrink(0).TextColor(spec.Tokens.StatusPlan)
						}
						if item.Active {
							subAccent := activityLoaderAccentColor(spec, activityLoaderSubagent)
							subMuted := t.TextMuted
							ui.Box(c.Key(fmt.Sprintf("tc-subagent-loader-%d-%d", msg.ID, idx))).
								Size(12, 12).
								Shrink(0).
								Draw(func(p *ui.Painter, r ui.Rect) {
									drawSubagentRelayLoader(p, r, subAccent, subMuted, strokeW, animate, reduceMotion, slowItem)
								})
						}
						ui.Text(c, "🤖 "+m.TimelineSubagentBadge()).
							FontSize(10).
							Bold().
							SingleLine().
							Shrink(0).
							TextColor(spec.Tokens.StatusPlan)
						ui.Text(c, item.Title).
							FontSize(11).
							SingleLine().
							TruncateMiddle().
							MinWidth(0).
							Grow(1).
							TextColor(t.Text)
						if item.Active {
							statusCol := spec.Tokens.StatusWorking
							ui.Text(c, m.ToolCallRunning()).
								FontSize(10).
								Bold().
								SingleLine().
								Shrink(0).
								TextColor(statusCol).
								Background(statusCol.Alpha(0.14)).
								Padding(1, 5).
								Radius(RadiusSM)
						}
					})
					if itemExpanded {
						app.renderActivityDetailDrawer(c, spec, msg.ID, idx, item)
					}
					continue
				}

				statusLabel, statusCol := activityItemStatusBadge(m, spec, item.Status)
				locText := formatActivityLocation(item)
				durText := formatActivityDuration(item.DurationMs)

				row := ui.Row(c.Key(fmt.Sprintf("tc-item-%d-%d", msg.ID, idx))).
					FillWidth().
					Padding(Space1, SpaceTight).
					Gap(SpaceTight).
					AlignItems(ui.Center).
					Radius(RadiusSM).
					Transition(transitionInteractiveColors())
				if hasDetails {
					row.Role(ui.RoleButton).
						Expanded(itemExpanded).
						Label(item.Title).
						Focusable().
						KeepFocus().
						TabStop(false).
						Cursor(ui.CursorPointer)
					switch {
					case row.Pressed():
						row.Background(spec.Tokens.MenuSelectedBg)
					case row.Hovered():
						row.Background(t.SurfaceHover)
					}
					if row.Clicked() {
						if app.activityItemExpanded == nil {
							app.activityItemExpanded = make(map[string]bool)
						}
						app.activityItemExpanded[detailKey] = !itemExpanded
					}
				}

				row.Children(func() {
					if hasDetails {
						chev := "▸"
						if itemExpanded {
							chev = "▾"
						}
						ui.Text(c, chev).
							FontSize(10).
							SingleLine().
							Shrink(0).
							TextColor(t.TextMuted)
					}

					if item.Active {
						kind := activityLoaderKindFor(item.Category, item.Kind, item.Name)
						loaderAccent := activityLoaderAccentColor(spec, kind)
						loaderMuted := t.TextMuted
						ui.Box(c.Key(fmt.Sprintf("tc-item-loader-%d-%d", msg.ID, idx))).
							Size(13, 13).
							Shrink(0).
							Draw(func(p *ui.Painter, r ui.Rect) {
								drawActivityLoader(p, r, kind, loaderAccent, loaderMuted, strokeW, animate, reduceMotion, slowItem)
							})
					} else {
						ui.Icon(c, activityItemIcon(item.Category)).
							Size(13, 13).
							Shrink(0).
							TextColor(t.TextMuted)
					}

					ui.Text(c, item.Title).
						FontSize(12).
						SingleLine().
						TruncateMiddle().
						MinWidth(0).
						Grow(1).
						TextColor(t.Text)

					if locText != "" {
						ui.Text(c, locText).
							FontSize(11).
							SingleLine().
							MaxWidth(130).
							TruncateMiddle().
							MinWidth(0).
							TextColor(t.TextMuted)
					}

					if item.Additions > 0 || item.Deletions > 0 {
						ui.Row(c).Gap(Space1).AlignItems(ui.Center).Shrink(0).Children(func() {
							if item.Additions > 0 {
								ui.Text(c, fmt.Sprintf("+%d", item.Additions)).
									FontSize(10).
									FontFeatures("tnum").
									SingleLine().
									TextColor(spec.BadgeAddition)
							}
							if item.Deletions > 0 {
								ui.Text(c, fmt.Sprintf("-%d", item.Deletions)).
									FontSize(10).
									FontFeatures("tnum").
									SingleLine().
									TextColor(spec.BadgeDeletion)
							}
						})
					}

					if durText != "" {
						ui.Text(c, durText).
							FontSize(10).
							FontFeatures("tnum").
							SingleLine().
							Shrink(0).
							TextColor(t.TextMuted)
					}

					ui.Text(c, statusLabel).
						FontSize(10).
						Bold().
						SingleLine().
						Shrink(0).
						TextColor(statusCol).
						Background(statusCol.Alpha(0.14)).
						Padding(1, 5).
						Radius(RadiusSM)
				})

				if itemExpanded {
					app.renderActivityDetailDrawer(c, spec, msg.ID, idx, item)
				}
			}
		})
}

func (app *App) renderActivityDetailDrawer(
	c *ui.Context,
	spec ThemeSpec,
	msgID, idx int,
	item client.ActivityItem,
) {
	t := c.Theme()
	m := app.msgs()

	ui.Column(c.Key(fmt.Sprintf("tc-detail-%d-%d", msgID, idx))).
		FillWidth().
		Margin(0, 0, SpaceHair, Space4).
		Padding(SpaceTight, Space2).
		Gap(Space1).
		Background(spec.Tokens.TrayBg).
		Border(1, spec.Tokens.HairlineBorder).
		Radius(RadiusSM).
		Transition(transitionDisclosureBody()).
		Children(func() {
			copyTarget := fmt.Sprintf("activity-detail-%d-%d", msgID, idx)
			copied := app.pairCopyTarget == copyTarget && c.Now().Before(app.pairCopyUntil)
			copyLabel := m.TimelineActivityCopyDetail()
			if copied {
				copyLabel = m.TimelineActivityCopiedDetail()
			}
			ui.Row(c.Key(fmt.Sprintf("tc-detail-hdr-%d-%d", msgID, idx))).
				FillWidth().
				Gap(Space2).
				AlignItems(ui.Center).
				Children(func() {
					if name := strings.TrimSpace(item.Name); name != "" && !strings.EqualFold(name, strings.TrimSpace(item.Title)) {
						ui.Text(c, name).
							FontSize(10).
							Bold().
							SingleLine().
							TruncateMiddle().
							MinWidth(0).
							MaxWidth(160).
							TextColor(t.TextMuted).
							Background(spec.Tokens.CardBg).
							Border(1, spec.Tokens.HairlineBorder).
							Padding(1, SpaceTight).
							Radius(RadiusSM)
					}
					ui.Spacer(c)
					copyBtn := ui.ButtonBase(c.Key(fmt.Sprintf("btn-tc-copy-%d-%d", msgID, idx))).
						Role(ui.RoleButton).
						Label(copyLabel).
						KeepFocus().
						TabStop(false).
						Shrink(0).
						Padding(SpaceHair, SpaceTight).
						Radius(RadiusSM).
						Cursor(ui.CursorPointer).
						Transition(transitionInteractiveColors())
					copyTextCol := t.TextMuted
					switch {
					case copied:
						copyBtn.Background(spec.Tokens.StatusDone.Alpha(0.14)).Border(1, spec.Tokens.StatusDone.Alpha(0.35))
						copyTextCol = spec.Tokens.StatusDone
					case copyBtn.Pressed():
						copyBtn.Background(spec.Tokens.MenuSelectedBg).Border(1, spec.Tokens.HairlineBorder)
						copyTextCol = t.Text
					case copyBtn.Hovered():
						copyBtn.Background(t.SurfaceHover).Border(1, spec.Tokens.HairlineBorder)
						copyTextCol = t.Text
					default:
						copyBtn.Background(spec.Tokens.CardBg).Border(1, spec.Tokens.HairlineBorder)
					}
					if copyBtn.Clicked() {
						if copyText := formatActivityDetailCopyText(m, item); copyText != "" {
							app.writeClipboardText(copyText)
							app.markCopiedFeedback(copyTarget)
						}
					}
					copyBtn.Children(func() {
						ui.Text(c, copyLabel).
							FontSize(10).
							Bold().
							SingleLine().
							TextColor(copyTextCol)
					})
				})

			if cmd := strings.TrimSpace(item.Command); cmd != "" {
				ui.Column(c).FillWidth().Gap(SpaceHair).Children(func() {
					ui.Text(c, m.TimelineActivityDetailCommand()).
						FontSize(10).
						Bold().
						TextColor(t.TextMuted)
					ui.Text(c, cmd).
						Selectable().
						FontSize(11).
						TextColor(t.Text)
				})
			}

			if summary := strings.TrimSpace(item.Summary); summary != "" {
				ui.Text(c, summary).
					Selectable().
					FontSize(11).
					TextColor(t.TextMuted)
			}

			if files := formatActivityFileEntries(item); len(files) > 0 {
				ui.Column(c).FillWidth().Gap(SpaceHair).Children(func() {
					ui.Text(c, m.TimelineActivityDetailFiles()).
						FontSize(10).
						Bold().
						TextColor(t.TextMuted)
					ui.Row(c).FillWidth().Gap(Space1).Wrap().Children(func() {
						for fi, f := range files {
							ui.Text(c, f.label).
								Key(fmt.Sprintf("tc-file-%d-%d-%d", msgID, idx, fi)).
								FontSize(11).
								SingleLine().
								TruncateMiddle().
								MinWidth(0).
								MaxWidth(220).
								Tooltip(f.tooltip).
								TextColor(t.Text).
								Background(spec.Tokens.CardBg).
								Border(1, spec.Tokens.HairlineBorder).
								Padding(1, SpaceTight).
								Radius(RadiusSM)
						}
					})
				})
			}

			if inputText := strings.TrimSpace(item.InputText); inputText != "" && strings.TrimSpace(item.Command) == "" {
				ui.Column(c).FillWidth().Gap(SpaceHair).Children(func() {
					ui.Text(c, m.TimelineActivityDetailInput()).
						FontSize(10).
						Bold().
						TextColor(t.TextMuted)
					ui.Scroll(c.Key(fmt.Sprintf("tc-input-scroll-%d-%d", msgID, idx))).
						FillWidth().
						MaxHeight(140).
						Padding(Space1, SpaceTight).
						Background(spec.Tokens.CardBg).
						Border(1, spec.Tokens.HairlineBorder).
						Radius(RadiusSM).
						Children(func() {
							ui.Text(c, inputText).
								Selectable().
								FontSize(11).
								TextColor(t.Text)
						})
				})
			}

			if output := strings.TrimSpace(item.Output); output != "" {
				preview, truncated, shownChars := truncateActivityOutput(output, activityOutputPreviewMaxRunes)
				ui.Column(c).FillWidth().Gap(SpaceHair).Children(func() {
					ui.Row(c).FillWidth().Gap(Space1).AlignItems(ui.Center).Wrap().Children(func() {
						ui.Text(c, m.TimelineActivityDetailOutput()).
							FontSize(10).
							Bold().
							TextColor(t.TextMuted)
						if truncated {
							ui.Text(c, m.TimelineActivityOutputTruncated(shownChars)).
								FontSize(10).
								TextColor(t.TextMuted)
						}
					})
					ui.Scroll(c.Key(fmt.Sprintf("tc-output-scroll-%d-%d", msgID, idx))).
						FillWidth().
						MaxHeight(140).
						Padding(Space1, SpaceTight).
						Background(spec.Tokens.CardBg).
						Border(1, spec.Tokens.HairlineBorder).
						Radius(RadiusSM).
						Children(func() {
							ui.Text(c, preview).
								Selectable().
								FontSize(11).
								TextColor(t.Text)
						})
				})
			}
		})
}
