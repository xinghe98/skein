package gui

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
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

	// activitySummaryRowH locks the collapsed activity summary text button
	// to a compact, invariant single-line height matching assistantMetaRowH
	// so active/failed badges and inline live previews never cause jitter.
	activitySummaryRowH float32 = 22

	// activityExpandedRowMinH keeps expanded tool/command rows visually compact
	// and height-stable when transitioning from running loader to settled icon.
	activityExpandedRowMinH float32 = 24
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
	if item.Collab != nil {
		c := item.Collab
		if strings.TrimSpace(c.Brief) != "" ||
			strings.TrimSpace(c.Summary) != "" ||
			strings.TrimSpace(c.Handoff) != "" ||
			len(c.BriefSections) > 0 ||
			len(c.SubTasks) > 0 ||
			len(c.Updates) > 0 ||
			len(c.FollowUps) > 0 ||
			strings.TrimSpace(c.ConversationID) != "" ||
			strings.TrimSpace(c.Phase) != "" {
			return true
		}
	}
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

func activityInputHasExtraFields(command, inputText string) bool {
	trimmedIn := strings.TrimSpace(inputText)
	if trimmedIn == "" {
		return false
	}
	trimmedCmd := strings.TrimSpace(command)
	if trimmedCmd == "" {
		return true
	}
	if trimmedIn == trimmedCmd {
		return false
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(trimmedIn), &obj); err == nil && obj != nil {
		for k, v := range obj {
			lk := strings.ToLower(strings.TrimSpace(k))
			if lk == "command" || lk == "cmd" {
				if sv, ok := v.(string); ok && strings.TrimSpace(sv) == trimmedCmd {
					continue
				}
			}
			if v == nil {
				continue
			}
			if sv, ok := v.(string); ok && strings.TrimSpace(sv) == "" {
				continue
			}
			return true
		}
		return false
	}
	return true
}

func hashActivityItemDetail(it client.ActivityItem) uint64 {
	h := fnv.New64a()
	writeStr := func(val string) {
		_, _ = h.Write([]byte(val))
		_, _ = h.Write([]byte{0})
	}
	writeStr(it.ID)
	writeStr(it.Name)
	writeStr(it.Title)
	writeStr(it.Status)
	writeStr(it.Command)
	writeStr(it.InputText)
	writeStr(it.Output)
	writeStr(it.Summary)
	for _, loc := range it.Locations {
		writeStr(fmt.Sprintf("%s:%d-%d", loc.Path, loc.StartLine, loc.EndLine))
	}
	for _, fp := range it.FilePaths {
		writeStr(fp)
	}
	return h.Sum64()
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
	if activityInputHasExtraFields(item.Command, item.InputText) {
		sections = append(sections, m.TimelineActivityDetailInput()+":\n"+strings.TrimSpace(item.InputText))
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

func activityItemAccessKind(item client.ActivityItem) string {
	if ak := strings.TrimSpace(item.AccessKind); ak != "" {
		return ak
	}
	return client.ClassifyActivityAccessKind(item.Kind, item.Name, string(item.Category))
}

// ActivityAccessDotColor returns the WCAG-safe semantic dot color for a tool
// step's access classification ("read", "write", "execute", "subagent").
func ActivityAccessDotColor(spec ThemeSpec, accessKind string) s.Color {
	switch strings.ToLower(strings.TrimSpace(accessKind)) {
	case client.ActivityAccessWrite:
		if spec.Tokens.StatusNeedsInput.IsSet() {
			return spec.Tokens.StatusNeedsInput
		}
		if spec.BadgeWarning.IsSet() {
			return spec.BadgeWarning
		}
	case client.ActivityAccessExecute:
		if spec.Tokens.StatusWorking.IsSet() {
			return spec.Tokens.StatusWorking
		}
	case client.ActivityAccessSubagent:
		if spec.UI != nil && spec.UI.Accent.IsSet() {
			return spec.UI.Accent
		}
		if spec.Tokens.StatusPlan.IsSet() {
			return spec.Tokens.StatusPlan
		}
	}
	if spec.Tokens.StatusMuted.IsSet() {
		return spec.Tokens.StatusMuted
	}
	if spec.UI != nil && spec.UI.TextMuted.IsSet() {
		return spec.UI.TextMuted
	}
	return s.Palette.TextMuted
}

func activityAccessLabel(m locales.Messages, accessKind string) string {
	switch strings.ToLower(strings.TrimSpace(accessKind)) {
	case client.ActivityAccessWrite:
		return m.ToolAccessWrite()
	case client.ActivityAccessExecute:
		return m.ToolAccessExecute()
	case client.ActivityAccessSubagent:
		return m.ToolAccessSubagent()
	default:
		return m.ToolAccessRead()
	}
}

// ActivityApprovalDecisionColors returns WCAG AA (>= 4.5:1) semantic foreground
// and background colors for a resolved tool approval decision chip.
func ActivityApprovalDecisionColors(spec ThemeSpec, decision string) (fg, bg s.Color) {
	switch strings.ToLower(strings.TrimSpace(decision)) {
	case client.ApprovalDecisionAllowedOnce:
		fg = spec.Tokens.StatusMuted
		if !fg.IsSet() {
			fg = s.Palette.TextMuted
		}
		bg = spec.Tokens.TrayBg
		if !bg.IsSet() {
			bg = s.Palette.SurfaceHover
		}
		return fg, bg
	case client.ApprovalDecisionAllowedSession:
		col := spec.Tokens.StatusDone
		if !col.IsSet() {
			col = spec.BadgeSuccess
		}
		return col, col.Alpha(0.14)
	case client.ApprovalDecisionDenied:
		col := spec.Tokens.StatusFailed
		if !col.IsSet() {
			col = spec.BadgeDeletion
		}
		return col, col.Alpha(0.14)
	default:
		return s.Transparent, s.Transparent
	}
}

func activityApprovalDecisionBadge(m locales.Messages, spec ThemeSpec, decision string) (string, s.Color, s.Color) {
	norm := strings.ToLower(strings.TrimSpace(decision))
	var label string
	switch norm {
	case client.ApprovalDecisionAllowedOnce:
		label = m.ApprovalDecisionAllowedOnce()
	case client.ApprovalDecisionAllowedSession:
		label = m.ApprovalDecisionAllowedSession()
	case client.ApprovalDecisionDenied:
		label = m.ApprovalDecisionDenied()
	default:
		return "", s.Transparent, s.Transparent
	}
	fg, bg := ActivityApprovalDecisionColors(spec, norm)
	return label, fg, bg
}

// shouldShowActivityDuration implements the <1s quiet duration rule: settled
// sub-second tool steps hide noisy millisecond durations while their detail
// drawer is collapsed unless hovered; opening the detail drawer or running >=1s
// always displays the duration.
func shouldShowActivityDuration(item client.ActivityItem, detailExpanded, hovered bool) bool {
	if formatActivityDuration(item.DurationMs) == "" {
		return false
	}
	if item.Active || detailExpanded || !client.IsFastActivityDuration(item.DurationMs) {
		return true
	}
	return hovered
}

type indexedActivityItem struct {
	idx  int
	key  string
	item client.ActivityItem
}

func findActivityItemByID(msg *timelineMessage, itemID string) (client.ActivityItem, bool) {
	if msg == nil || itemID == "" {
		return client.ActivityItem{}, false
	}
	for _, it := range resolveMessageActivity(msg).Items {
		if it.ID == itemID {
			return it, true
		}
	}
	return client.ActivityItem{}, false
}

// renderTimelineActivitySection renders the compact, height-locked horizontal
// activity summary bar ("折叠框") with inline live running preview, preserved
// colleague collaboration cards, and click-to-expand detail panel.
func (app *App) renderTimelineActivitySection(_ ThemeSpec, threadID string, msgID int, msgIdxFn func() int) {
	c := ui.Current()
	resolveMsg := func() *timelineMessage {
		_, cur := app.resolveTimelineMessage(threadID, msgID, msgIdxFn)
		return cur
	}

	hasActivityFn := func() bool {
		app.timelineRev.Get()
		app.themeRev.Get()
		msg := resolveMsg()
		if msg == nil {
			return false
		}
		sum := resolveMessageActivity(msg)
		if len(sum.Items) == 0 && strings.TrimSpace(msg.WorkLogFiles) == "" {
			return false
		}
		return formatActivitySummaryText(app.msgs(), sum, msg.WorkLogFiles) != ""
	}

	ui.Show(hasActivityFn, func() {
		summaryTextFn := func() string {
			app.timelineRev.Get()
			app.themeRev.Get()
			msg := resolveMsg()
			if msg == nil {
				return ""
			}
			return formatActivitySummaryText(app.msgs(), resolveMessageActivity(msg), msg.WorkLogFiles)
		}

		inlinePreviewFn := func() string {
			app.timelineRev.Get()
			msg := resolveMsg()
			if msg == nil || app.isToolsExpanded(msg) {
				return ""
			}
			preview := client.InlineActiveActivityPreview(resolveMessageActivity(msg))
			if preview == "" {
				return ""
			}
			return "· " + preview
		}

		expandedFn := func() bool {
			app.timelineRev.Get()
			msg := resolveMsg()
			return msg != nil && app.isToolsExpanded(msg)
		}

		sectionCol := ui.Column().Key(fmt.Sprintf("activity-section-%d", msgID)).
			Style(s.Width(s.Fill), s.Gap(Space1))

		sectionCol.Children(func() {
			// 1. Borderless inline activity summary text button (matches Thinking toggle rhythm).
			// Live running tool/command headlines render inline inside this single line
			// rather than mounting separate rows below, guaranteeing 0px vertical jitter.
			ui.Row().Key(fmt.Sprintf("worklog-wrap-%d", msgID)).
				Style(s.Width(s.Fill), s.MinWidth(0), s.Align(s.Center)).
				Children(func() {
					summaryRow := ui.Row().Key(fmt.Sprintf("worklog-row-%d", msgID)).
						Role(ui.RoleButton).
						Group().
						Expanded(expandedFn).
						Label(func() string {
							app.timelineRev.Get()
							app.themeRev.Get()
							msg := resolveMsg()
							if msg == nil {
								return ""
							}
							sum := resolveMessageActivity(msg)
							st := formatActivitySummaryText(app.msgs(), sum, msg.WorkLogFiles)
							if app.isToolsExpanded(msg) {
								return app.msgs().TimelineActivityCollapseLabel(st)
							}
							return app.msgs().TimelineActivityExpandLabel(st)
						}).
						Focusable().
						KeepFocus().
						TabStop(false).
						Style(
							s.MaxWidth(s.Fill),
							s.MinWidth(0),
							s.Height(activitySummaryRowH),
							s.Padding(0, SpaceTight),
							s.Margin(0, 0, 0, -SpaceTight),
							s.Gap(Space1),
							s.Align(s.Center),
							s.Radius(RadiusSM),
							s.Cursor(s.CursorPointer),
							transitionInteractiveColors().attr(),
							s.Dynamic(func() s.Attr {
								app.themeRev.Get()
								spec := app.currentTheme()
								return s.Of(
									s.Hover(s.Background(s.Palette.SurfaceHover)),
									s.Pressed(s.Background(spec.Tokens.MenuSelectedBg)),
								)
							}),
						)

					var (
						workLogSettleProgress float32 = 1
						workLogStitchCol              = s.Transparent
						workLogShuttleCol             = s.Transparent
					)
					app.bindShuttleTransitionSweep(c, summaryRow, func() bool {
						app.timelineRev.Get()
						return resolveMessageActivity(resolveMsg()).ActiveCount > 0
					}, &workLogSettleProgress)
					ui.Effect(func() {
						app.themeRev.Get()
						tok := app.surfaceTokens()
						nextStitch := tok.StatusDone.MixOklab(tok.HairlineBorder, 0.35)
						nextShuttle := tok.StatusDone
						if nextStitch != workLogStitchCol || nextShuttle != workLogShuttleCol {
							workLogStitchCol = nextStitch
							workLogShuttleCol = nextShuttle
							summaryRow.Repaint()
						}
					})
					summaryRow.Draw(func(p *ui.Painter, r ui.Rect) {
						drawWorkLogShuttleSettle(p, r, workLogStitchCol, workLogShuttleCol, workLogSettleProgress)
					})

					summaryRow.OnClick(func() {
						msg := resolveMsg()
						if msg == nil {
							return
						}
						sum := resolveMessageActivity(msg)
						if len(sum.Items) > 0 {
							if app.toolsExpanded == nil {
								app.toolsExpanded = make(map[string]bool)
							}
							fk := msg.toolFoldKey()
							app.toolsExpanded[fk] = !app.toolsExpanded[fk]
							app.notifyTimeline()
						} else if app.activeProjectIsGit() {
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
							sum := resolveMessageActivity(resolveMsg())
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
								ui.Box().Key(fmt.Sprintf("activity-summary-loader-%d", msgID)).
									Style(s.Width(12), s.Height(12), s.NoShrink(true)).
									Draw(func(p *ui.Painter, r ui.Rect) {
										var startedAt time.Time
										if domItem, ok := dominantActiveActivityItem(resolveMessageActivity(resolveMsg())); ok {
											startedAt = domItem.StartedAt
										}
										slowSummary := !startedAt.IsZero() && !p.Now().IsZero() && p.Now().Sub(startedAt) > thinkingLoaderSlowAfter
										drawActivityLoader(p, r, k.kind, loaderAccent, loaderMuted, strokeW, k.animate, k.reduceMotion, slowSummary)
									})
							} else if k.active {
								ui.Icon(iconWrench).
									Style(s.Width(12), s.Height(12), s.NoShrink(true), s.TextColor(spec.Tokens.StatusWorking))
							} else {
								ui.Icon(iconWrench).
									Style(
										s.Width(12),
										s.Height(12),
										s.NoShrink(true),
										s.TextColor(s.Palette.TextMuted),
										s.GroupHover(s.TextColor(s.Palette.Text)),
									)
							}
						})

						ui.Text(summaryTextFn).
							Style(
								s.Font(platformChatFont()),
								s.FontSize(chatRowFontSize),
								s.FontFeatures("tnum"),
								s.SingleLine(true),
								s.MinWidth(0),
								s.Dynamic(func() s.Attr {
									app.timelineRev.Get()
									if resolveMessageActivity(resolveMsg()).ActiveCount > 0 {
										return s.TextColor(s.Palette.Text)
									}
									return s.Of(
										s.TextColor(s.Palette.TextMuted),
										s.GroupHover(s.TextColor(s.Palette.Text)),
										s.GroupPressed(s.TextColor(s.Palette.Text)),
									)
								}),
							).
							TruncateMiddle()

						ui.Show(func() bool {
							return inlinePreviewFn() != ""
						}, func() {
							ui.Text(inlinePreviewFn).
								Key(fmt.Sprintf("activity-inline-preview-%d", msgID)).
								Style(
									s.Font(platformChatFont()),
									s.FontSize(chatDetailFontSize),
									s.SingleLine(true),
									s.MinWidth(0),
									s.TextColor(s.Palette.TextMuted),
								).
								TruncateMiddle()
						})

						ui.Show(func() bool {
							app.timelineRev.Get()
							msg := resolveMsg()
							return msg != nil && !app.isToolsExpanded(msg) && resolveMessageActivity(msg).ActiveCount > 0
						}, func() {
							ui.Text(func() string {
								app.timelineRev.Get()
								app.themeRev.Get()
								return app.msgs().TimelineActivityActiveBadge(resolveMessageActivity(resolveMsg()).ActiveCount)
							}).Key(fmt.Sprintf("activity-active-badge-%d", msgID)).
								Style(
									s.FontSize(chatBadgeFontSize),
									s.FontWeight(s.Bold),
									s.FontFeatures("tnum"),
									s.SingleLine(true),
									s.NoShrink(true),
									s.Padding(0, 5),
									s.Radius(RadiusSM),
									s.Dynamic(func() s.Attr {
										app.themeRev.Get()
										col := app.currentTheme().Tokens.StatusWorking
										return s.Of(s.TextColor(col), s.Background(col.Alpha(0.14)))
									}),
								)
						})

						ui.Show(func() bool {
							app.timelineRev.Get()
							msg := resolveMsg()
							return msg != nil && !app.isToolsExpanded(msg) && resolveMessageActivity(msg).FailedCount > 0
						}, func() {
							ui.Text(func() string {
								app.timelineRev.Get()
								app.themeRev.Get()
								return app.msgs().TimelineActivityFailedBadge(resolveMessageActivity(resolveMsg()).FailedCount)
							}).Key(fmt.Sprintf("activity-failed-badge-%d", msgID)).
								Style(
									s.FontSize(chatBadgeFontSize),
									s.FontWeight(s.Bold),
									s.FontFeatures("tnum"),
									s.SingleLine(true),
									s.NoShrink(true),
									s.Padding(0, 5),
									s.Radius(RadiusSM),
									s.Dynamic(func() s.Attr {
										app.themeRev.Get()
										col := app.currentTheme().Tokens.StatusFailed
										return s.Of(s.TextColor(col), s.Background(col.Alpha(0.14)))
									}),
								)
						})

						app.renderDisclosureChevron(expandedFn)
					})
				})

			// 2. Colleague cards remain visible while tool details are folded and open
			// a full-width below-row Collaboration Ledger without opening the tool list.
			// Key on {ptr, foldKey} so in-place Pass-3 adoption of turn-pending-* -> msg-*
			// rebinds the foldKey and keeps Locate + expanded drawers synchronized.
			type foldedSubagentKey struct {
				ptr     *timelineMessage
				foldKey string
			}
			ui.DynamicOn(func() foldedSubagentKey {
				app.timelineRev.Get()
				curMsg := resolveMsg()
				if curMsg == nil {
					return foldedSubagentKey{}
				}
				return foldedSubagentKey{
					ptr:     curMsg,
					foldKey: curMsg.toolFoldKey(),
				}
			}, func(k foldedSubagentKey) {
				if k.ptr == nil {
					return
				}
				app.renderFoldedSubagentSection(k.ptr, k.foldKey)
			})

			// 3. Expanded deduplicated activity detail panel.
			ui.Show(func() bool {
				app.timelineRev.Get()
				msg := resolveMsg()
				return msg != nil && app.isToolsExpanded(msg) && len(resolveMessageActivity(msg).Items) > 0
			}, func() {
				app.renderExpandedActivityPanel(app.currentTheme(), resolveMsg, msgID)
			})
		})
	})
}

func (app *App) renderExpandedActivityPanel(
	_ ThemeSpec,
	resolveMsg func() *timelineMessage,
	msgID int,
) {
	c := ui.Current()

	bodyCol := ui.Column().Key(fmt.Sprintf("tools-body-%d", msgID)).
		Style(
			s.Width(s.Fill),
			s.Padding(Space1, 0, Space1, Space3),
			s.Gap(SpaceHair),
			transitionDisclosureBody().attr(),
		)
	railCol := s.Palette.Border
	ui.Effect(func() {
		app.themeRev.Get()
		nextRail := app.currentTheme().Tokens.HairlineBorder
		if nextRail != railCol {
			railCol = nextRail
			bodyCol.Repaint()
		}
	})
	bodyCol.Draw(func(p *ui.Painter, r ui.Rect) {
		if r.W <= 0 || r.H <= 4 {
			return
		}
		p.Fill(ui.Rect{X: r.X, Y: r.Y + 2, W: 1, H: r.H - 4}, resolvePainterColor(p, railCol), 0)
	})
	bodyCol.Children(func() {
			ui.For(func() []indexedActivityItem {
				app.timelineRev.Get()
				items := resolveMessageActivity(resolveMsg()).Items
				out := make([]indexedActivityItem, 0, len(items))
				seenIDs := make(map[string]int, len(items))
				for i, it := range items {
					// Linked send_message follow-ups are already folded into their target
					// colleague's Collaboration Ledger and must not clutter the tool list.
					if it.Collab != nil && it.Collab.Kind == client.CollabKindFollowUp && it.Collab.LinkedItemID != "" {
						continue
					}
					base := strings.TrimSpace(it.ID)
					if base == "" {
						base = fmt.Sprintf("anon-%s-%s-%d", it.Category, it.Name, i)
					}
					occ := seenIDs[base]
					seenIDs[base] = occ + 1
					stableKey := base
					if occ > 0 {
						stableKey = fmt.Sprintf("%s#%d", base, occ)
					}
					out = append(out, indexedActivityItem{idx: i, key: stableKey, item: it})
				}
				return out
			}, func(e indexedActivityItem) string {
				return e.key
			}, func(e indexedActivityItem) {
				idx := e.idx
				itemKey := e.key
				itemID := e.item.ID
				fallbackItem := e.item
				resolveItem := func() client.ActivityItem {
					if it, ok := findActivityItemByID(resolveMsg(), itemID); ok {
						return it
					}
					return fallbackItem
				}

				if fallbackItem.Category == client.ActivityCategorySubagent {
					type expSubKey struct {
						ptr     *timelineMessage
						foldKey string
					}
					ui.DynamicOn(func() expSubKey {
						app.timelineRev.Get()
						curMsg := resolveMsg()
						if curMsg == nil {
							return expSubKey{}
						}
						return expSubKey{ptr: curMsg, foldKey: curMsg.toolFoldKey()}
					}, func(sk expSubKey) {
						if sk.ptr == nil {
							return
						}
						app.renderExpandedSubagentEntry(sk.ptr, sk.foldKey, idx, resolveItem())
					})
					return
				}

				hasDetailsFn := func() bool {
					app.timelineRev.Get()
					return activityItemHasDetails(resolveItem())
				}
				itemExpandedFn := func() bool {
					app.timelineRev.Get()
					curMsg := resolveMsg()
					if curMsg == nil {
						return false
					}
					return activityItemHasDetails(resolveItem()) &&
						app.isActivityItemExpanded(activityDetailKey(curMsg.toolFoldKey(), itemID))
				}

				rowHovered := ui.NewSignal(false)
				renderRowContents := func(expandable bool) {
					if expandable {
						app.renderDisclosureChevron(itemExpandedFn)
					}

					type itemLeadingKey struct {
						active       bool
						category     client.ActivityCategory
						kind         activityLoaderKind
						themeRev     uint64
						animate      bool
						reduceMotion bool
					}
					ui.DynamicOn(func() itemLeadingKey {
						app.timelineRev.Get()
						tRev := app.themeRev.Get()
						it := resolveItem()
						isBg := false
						if !it.Active {
							if th := app.activeThread(); th != nil && !isThreadRunningItem(th) {
								_, isBg = threadActiveBackgroundTools(th)[strings.TrimSpace(it.ID)]
							}
						}
						return itemLeadingKey{
							active:       it.Active || isBg,
							category:     it.Category,
							kind:         activityLoaderKindFor(it.Category, it.Kind, it.Name),
							themeRev:     tRev,
							animate:      app.shouldAnimateThinkingIn(c),
							reduceMotion: c.Preferences().ReduceMotion,
						}
					}, func(k itemLeadingKey) {
						if k.active {
							spec := app.currentTheme()
							loaderAccent := activityLoaderAccentColor(spec, k.kind)
							loaderMuted := spec.UI.TextMuted
							strokeW := GlyphStrokeWeight(spec.Dark)
							ui.Box().Key(fmt.Sprintf("tc-item-loader-%d-%s", msgID, itemKey)).
								Style(s.Width(12), s.Height(12), s.NoShrink(true)).
								Draw(func(p *ui.Painter, r ui.Rect) {
									it := resolveItem()
									isBg := false
									if !it.Active {
										if th := app.activeThread(); th != nil && !isThreadRunningItem(th) {
											_, isBg = threadActiveBackgroundTools(th)[strings.TrimSpace(it.ID)]
										}
									}
									slowItem := isBg || (!it.StartedAt.IsZero() && !p.Now().IsZero() && p.Now().Sub(it.StartedAt) > thinkingLoaderSlowAfter)
									col := loaderAccent
									if isBg && spec.Tokens.StatusBackground.IsSet() {
										col = spec.Tokens.StatusBackground
									}
									drawActivityLoader(p, r, k.kind, col, loaderMuted, strokeW, k.animate, k.reduceMotion, slowItem)
								})
							return
						}
						ui.Icon(activityItemIcon(k.category)).
							Style(s.Width(12), s.Height(12), s.NoShrink(true), s.TextColor(s.Palette.TextMuted))
					})

					accessLabelFn := func() string {
						app.timelineRev.Get()
						app.themeRev.Get()
						return activityAccessLabel(app.msgs(), activityItemAccessKind(resolveItem()))
					}
					ui.Box().Key(fmt.Sprintf("tc-access-dot-%d-%s", msgID, itemKey)).
						Role(ui.RoleImage).
						Label(accessLabelFn).
						Tooltip(accessLabelFn).
						Style(
							s.Width(6),
							s.Height(6),
							s.Radius(RadiusPill),
							s.NoShrink(true),
							s.Background(func() s.Color {
								app.timelineRev.Get()
								app.themeRev.Get()
								return ActivityAccessDotColor(app.currentTheme(), activityItemAccessKind(resolveItem()))
							}),
						)

					ui.Text(func() string {
						app.timelineRev.Get()
						return resolveItem().Title
					}).
						Style(s.Font(platformChatFont()), s.FontSize(chatDetailFontSize), s.SingleLine(true), s.MinWidth(0), s.Grow(1), s.TextColor(s.Palette.Text)).
						TruncateMiddle()

					ui.Show(func() bool {
						app.timelineRev.Get()
						return formatActivityLocation(resolveItem()) != ""
					}, func() {
						ui.Text(func() string {
							app.timelineRev.Get()
							return formatActivityLocation(resolveItem())
						}).
							Style(s.FontSize(chatDetailFontSize), s.SingleLine(true), s.MaxWidth(130), s.MinWidth(0), s.TextColor(s.Palette.TextMuted)).
							TruncateMiddle()
					})

					ui.Show(func() bool {
						app.timelineRev.Get()
						it := resolveItem()
						return it.Additions > 0 || it.Deletions > 0
					}, func() {
						ui.Row().Style(s.Gap(Space1), s.Align(s.Center), s.NoShrink(true)).Children(func() {
							ui.Show(func() bool {
								app.timelineRev.Get()
								return resolveItem().Additions > 0
							}, func() {
								ui.Text(func() string {
									app.timelineRev.Get()
									return fmt.Sprintf("+%d", resolveItem().Additions)
								}).
									Style(
										s.FontSize(chatBadgeFontSize),
										s.FontFeatures("tnum"),
										s.SingleLine(true),
										s.TextColor(func() s.Color {
											app.themeRev.Get()
											return app.currentTheme().BadgeAddition
										}),
									)
							})
							ui.Show(func() bool {
								app.timelineRev.Get()
								return resolveItem().Deletions > 0
							}, func() {
								ui.Text(func() string {
									app.timelineRev.Get()
									return fmt.Sprintf("-%d", resolveItem().Deletions)
								}).
									Style(
										s.FontSize(chatBadgeFontSize),
										s.FontFeatures("tnum"),
										s.SingleLine(true),
										s.TextColor(func() s.Color {
											app.themeRev.Get()
											return app.currentTheme().BadgeDeletion
										}),
									)
							})
						})
					})

					ui.Show(func() bool {
						app.timelineRev.Get()
						return shouldShowActivityDuration(resolveItem(), itemExpandedFn(), rowHovered.Get())
					}, func() {
						durAttrs := []s.Attr{
							s.Font(platformChatFont()),
							s.FontSize(chatBadgeFontSize),
							s.FontFeatures("tnum"),
							s.SingleLine(true),
							s.NoShrink(true),
							s.TextColor(s.Palette.TextMuted),
						}
						isFastHoverReveal := ui.Untrack(func() bool {
							it := resolveItem()
							return !it.Active && !itemExpandedFn() && client.IsFastActivityDuration(it.DurationMs)
						})
						if isFastHoverReveal {
							fastHoverTr := transitionHoverRevealAsymmetric()
							fastHoverTr.Enter = fadePose(0, 0)
							fastHoverTr.Exit = fadePose(0, 0)
							durAttrs = append(durAttrs, fastHoverTr.attr())
						}
						ui.Text(func() string {
							app.timelineRev.Get()
							return formatActivityDuration(resolveItem().DurationMs)
						}).Key(fmt.Sprintf("tc-duration-%d-%s", msgID, itemKey)).
							Style(durAttrs...)
					})

					ui.Show(func() bool {
						app.timelineRev.Get()
						app.themeRev.Get()
						lbl, _, _ := activityApprovalDecisionBadge(app.msgs(), app.currentTheme(), resolveItem().ApprovalDecision)
						return lbl != ""
					}, func() {
						ui.Text(func() string {
							app.timelineRev.Get()
							app.themeRev.Get()
							lbl, _, _ := activityApprovalDecisionBadge(app.msgs(), app.currentTheme(), resolveItem().ApprovalDecision)
							return lbl
						}).Key(fmt.Sprintf("tc-approval-decision-%d-%s", msgID, itemKey)).
							Style(
								s.Font(platformChatFont()),
								s.FontSize(chatBadgeFontSize),
								s.FontWeight(s.Medium),
								s.SingleLine(true),
								s.NoShrink(true),
								s.Padding(0, 5),
								s.Radius(RadiusSM),
								s.Dynamic(func() s.Attr {
									app.timelineRev.Get()
									app.themeRev.Get()
									_, fg, bg := activityApprovalDecisionBadge(app.msgs(), app.currentTheme(), resolveItem().ApprovalDecision)
									return s.Of(s.TextColor(fg), s.Background(bg))
								}),
							)
					})

					ui.Text(func() string {
						app.timelineRev.Get()
						app.themeRev.Get()
						it := resolveItem()
						if th := app.activeThread(); th != nil && !isThreadRunningItem(th) {
							if _, isBg := threadActiveBackgroundTools(th)[strings.TrimSpace(it.ID)]; isBg {
								return app.msgs().BgActivityRunningBadge()
							}
						}
						lbl, _ := activityItemStatusBadge(app.msgs(), app.currentTheme(), it.Status)
						return lbl
					}).Style(
						s.FontSize(chatBadgeFontSize),
						s.FontWeight(s.Bold),
						s.SingleLine(true),
						s.NoShrink(true),
						s.Padding(0, 5),
						s.Radius(RadiusSM),
						s.Dynamic(func() s.Attr {
							app.timelineRev.Get()
							app.themeRev.Get()
							it := resolveItem()
							spec := app.currentTheme()
							if th := app.activeThread(); th != nil && !isThreadRunningItem(th) {
								if _, isBg := threadActiveBackgroundTools(th)[strings.TrimSpace(it.ID)]; isBg {
									col := spec.Tokens.StatusBackground
									if col.A == 0 {
										col = spec.Tokens.StatusWorking
									}
									return s.Of(s.TextColor(col), s.Background(col.Alpha(0.14)))
								}
							}
							_, statusCol := activityItemStatusBadge(app.msgs(), spec, it.Status)
							return s.Of(s.TextColor(statusCol), s.Background(statusCol.Alpha(0.14)))
						}),
					)
				}

				ui.DynamicOn(hasDetailsFn, func(expandable bool) {
					baseStyle := []s.Attr{
						s.Width(s.Fill),
						s.MinHeight(activityExpandedRowMinH),
						s.Padding(SpaceHair, SpaceTight),
						s.Gap(SpaceTight),
						s.Align(s.Center),
						s.Radius(RadiusSM),
					}
					if !expandable {
						ui.Row().Key(fmt.Sprintf("tc-item-%d-%s", msgID, itemKey)).
							Group().
							OnHover(func(in bool) {
								rowHovered.Set(in)
							}).
							Style(baseStyle...).
							Children(func() {
								renderRowContents(false)
							})
						return
					}
					row := ui.Row().Key(fmt.Sprintf("tc-item-%d-%s", msgID, itemKey)).
						Role(ui.RoleButton).
						Group().
						Expanded(itemExpandedFn).
						Label(func() string {
							app.timelineRev.Get()
							return resolveItem().Title
						}).
						Focusable().
						KeepFocus().
						TabStop(false).
						OnHover(func(in bool) {
							rowHovered.Set(in)
						}).
						Style(append(baseStyle,
							transitionInteractiveColors().attr(),
							s.Cursor(s.CursorPointer),
							s.Dynamic(func() s.Attr {
								app.themeRev.Get()
								spec := app.currentTheme()
								return s.Of(
									s.Hover(s.Background(s.Palette.SurfaceHover)),
									s.Pressed(s.Background(spec.Tokens.MenuSelectedBg)),
								)
							}),
						)...).
						OnClick(func() {
							curMsg := resolveMsg()
							if curMsg == nil || !activityItemHasDetails(resolveItem()) {
								return
							}
							if app.activityItemExpanded == nil {
								app.activityItemExpanded = make(map[string]bool)
							}
							dk := activityDetailKey(curMsg.toolFoldKey(), itemID)
							app.activityItemExpanded[dk] = !app.activityItemExpanded[dk]
							app.notifyTimeline()
						})
					row.Children(func() {
						renderRowContents(true)
					})
				})

				ui.Show(itemExpandedFn, func() {
					type expandedDetailSig struct {
						contentHash uint64
						themeRev    uint64
					}
					ui.DynamicOn(func() expandedDetailSig {
						app.timelineRev.Get()
						it := resolveItem()
						return expandedDetailSig{
							contentHash: hashActivityItemDetail(it),
							themeRev:    app.themeRev.Get(),
						}
					}, func(_ expandedDetailSig) {
						it := resolveItem()
						if it.Collab != nil && it.Collab.Kind == client.CollabKindFollowUp && it.Collab.LinkedItemID == "" {
							if curMsg := resolveMsg(); curMsg != nil {
								app.renderUnlinkedFollowUpDrawer(curMsg, curMsg.toolFoldKey(), idx, it)
								return
							}
						}
						app.renderActivityDetailDrawer(app.currentTheme(), msgID, itemKey, it, func() {
							curMsg := resolveMsg()
							if curMsg == nil {
								return
							}
							if app.activityItemExpanded == nil {
								return
							}
							dk := activityDetailKey(curMsg.toolFoldKey(), itemID)
							if app.activityItemExpanded[dk] {
								app.activityItemExpanded[dk] = false
								app.notifyTimeline()
							}
						})
					})
				})
			})

			app.renderExpandedCardCollapseFooter(fmt.Sprintf("btn-activity-collapse-%d", msgID), true, func() {
				curMsg := resolveMsg()
				if curMsg == nil || app.toolsExpanded == nil {
					return
				}
				fk := curMsg.toolFoldKey()
				if app.toolsExpanded[fk] {
					app.toolsExpanded[fk] = false
					app.notifyTimeline()
				}
			})
		})
}

func (app *App) renderActivityDetailDrawer(
	_ ThemeSpec,
	msgID int,
	itemKey string,
	item client.ActivityItem,
	onCollapse func(),
) {
	c := ui.Current()
	copyTarget := fmt.Sprintf("activity-detail-%d-%s", msgID, itemKey)
	isCopiedFn := func() bool {
		app.overlayRev.Get()
		return app.pairCopyTarget == copyTarget && c.Now().Before(app.pairCopyUntil)
	}

	tonalWellStyle := s.Dynamic(func() s.Attr {
		app.themeRev.Get()
		spec := app.currentTheme()
		return s.Of(
			s.Background(spec.Tokens.InsetFrameBg),
			s.BorderWidth(0),
		)
	})

	ui.Column().Key(fmt.Sprintf("tc-detail-%d-%s", msgID, itemKey)).
		Style(
			s.Width(s.Fill),
			s.Margin(SpaceHair, 0, SpaceHair, 0),
			s.Padding(SpaceTight, Space2, SpaceTight, Space4),
			s.Gap(Space1),
			s.Radius(0),
			transitionDisclosureBody().attr(),
			s.Dynamic(func() s.Attr {
				app.themeRev.Get()
				spec := app.currentTheme()
				insetBg := spec.SidebarBg
				if insetBg.A == 0 {
					insetBg = spec.Tokens.TrayBg
				}
				return s.Of(
					s.Background(insetBg),
					s.BorderWidth(1, 0, 0, 0),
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

			ui.Row().Key(fmt.Sprintf("tc-detail-hdr-%d-%s", msgID, itemKey)).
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
								tonalWellStyle,
							).TruncateMiddle()
					}
					ui.Spacer()
					copyBtn := ui.ButtonBase().Key(fmt.Sprintf("btn-tc-copy-%d-%s", msgID, itemKey)).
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
										s.BorderWidth(0),
									)
								}
								return s.Of(
									s.Background(spec.Tokens.SecondaryBtnBg),
									s.BorderWidth(0),
									s.Hover(s.Background(spec.Tokens.SecondaryBtnHover)),
									s.Pressed(s.Background(spec.Tokens.SecondaryBtnActive)),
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
					ui.ScrollView().Key(fmt.Sprintf("tc-cmd-scroll-%d-%s", msgID, itemKey)).
						Style(
							s.Width(s.Fill),
							s.MaxHeight(140),
							s.Padding(Space1, SpaceTight),
							s.Radius(RadiusSM),
							tonalWellStyle,
						).
						Children(func() {
							ui.Text(cmd).
								Selectable().
								Style(s.Font(platformCodeFont()), s.FontSize(chatDetailFontSize), s.TextColor(s.Palette.Text))
						})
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
							fp := f.label
							tip := f.tooltip
							btn := ui.ButtonBase().
								Key(fmt.Sprintf("tc-file-%d-%s-%d", msgID, itemKey, fi)).
								Role(ui.RoleButton).
								Label(fp).
								Tooltip(tip).
								KeepFocus().
								TabStop(false).
								Style(
									s.MinWidth(0),
									s.MaxWidth(220),
									s.Padding(1, SpaceTight),
									s.Radius(RadiusSM),
									s.Align(s.Center),
									s.Cursor(s.CursorPointer),
									transitionInteractiveColors().attr(),
									tonalWellStyle,
									s.Hover(s.Background(s.Palette.SurfaceHover)),
								)
							btn.Children(func() {
								ui.Text(fp).
									Style(
										s.FontSize(chatDetailFontSize),
										s.SingleLine(true),
										s.MinWidth(0),
										s.TextColor(s.Palette.Text),
									).TruncateMiddle()
							})
							btn.OnClick(func() {
								app.handleMarkdownLink(fp)
							})
						}
					})
				})
			}

			if activityInputHasExtraFields(item.Command, item.InputText) {
				inputText := strings.TrimSpace(item.InputText)
				ui.Column().Style(s.Width(s.Fill), s.Gap(SpaceHair)).Children(func() {
					ui.Text(func() string {
						app.themeRev.Get()
						return app.msgs().TimelineActivityDetailInput()
					}).Style(s.FontSize(chatBadgeFontSize), s.FontWeight(s.Bold), s.TextColor(s.Palette.TextMuted))
					ui.ScrollView().Key(fmt.Sprintf("tc-input-scroll-%d-%s", msgID, itemKey)).
						Style(
							s.Width(s.Fill),
							s.MaxHeight(140),
							s.Padding(Space1, SpaceTight),
							s.Radius(RadiusSM),
							tonalWellStyle,
						).
						Children(func() {
							ui.Text(inputText).
								Selectable().
								Style(s.Font(platformCodeFont()), s.FontSize(chatDetailFontSize), s.TextColor(s.Palette.Text))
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
					ui.ScrollView().Key(fmt.Sprintf("tc-output-scroll-%d-%s", msgID, itemKey)).
						Style(
							s.Width(s.Fill),
							s.MaxHeight(140),
							s.Padding(Space1, SpaceTight),
							s.Radius(RadiusSM),
							tonalWellStyle,
						).
						Children(func() {
							ui.Text(preview).
								Selectable().
								Style(s.Font(platformCodeFont()), s.FontSize(chatDetailFontSize), s.TextColor(s.Palette.Text))
						})
				})
			}

			if onCollapse != nil {
				app.renderExpandedCardCollapseFooter(fmt.Sprintf("btn-tc-detail-collapse-%d-%s", msgID, itemKey), true, onCollapse)
			}
		})
}

// drawWorkLogShuttleSettle paints the finite 340ms Selvedge & Shuttle tension
// stitch along the bottom edge of a WorkLog summary bar when active tool calls
// settle to done, returning to rest completely still at progress >= 1.
func drawWorkLogShuttleSettle(p *ui.Painter, r ui.Rect, stitchCol, shuttleCol s.Color, progress float32) {
	if progress <= 0 || progress >= 1 || r.W < 24 || r.H < 10 {
		return
	}
	stitchCol = resolvePainterColor(p, stitchCol)
	shuttleCol = resolvePainterColor(p, shuttleCol)
	if stitchCol.A == 0 && shuttleCol.A == 0 {
		return
	}
	fade := float32(1.0)
	if progress > 0.72 {
		fade = max(float32(0), (1.0-progress)/0.28)
	}
	x0 := r.X + Space2
	x1 := r.X + r.W - Space2
	if x1 <= x0+8 {
		return
	}
	y := r.Y + r.H - 1.5
	curX := x0 + (x1-x0)*progress
	p.Line(x0, y, curX, y, 1.15, stitchCol.Alpha(0.70*fade))

	var lens ui.Path
	lens.MoveTo(curX-3.5, y).QuadTo(curX, y-1.6, curX+3.5, y).QuadTo(curX, y+1.6, curX-3.5, y).Close()
	p.FillPath(&lens, shuttleCol.Alpha(0.90*fade))
}
