package gui

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
)

// renderTimelineDiffSummary renders a compact, borderless Codex Desktop–style
// inline diff summary ("21 files changed  +1,499  ›") beneath an assistant
// timeline message. Counts come from the message's own diff snapshot (set in
// pool_bridge when the reply was projected), never from the live app.diffFiles
// of whatever worktree is active now. Clicking opens the Diff tab.
func (app *App) renderTimelineDiffSummary(c *ui.Context, spec ThemeSpec, th *threadItem, msg *timelineMessage) {
	if th == nil || msg == nil {
		return
	}
	t := c.Theme()
	m := app.msgs()

	fileCount, additions, deletions := msg.FilesChanged, msg.DiffAdd, msg.DiffDel
	if fileCount == 0 && additions == 0 && deletions == 0 {
		// Legacy snapshot without per-message stats: fall back to thread totals.
		additions, deletions = th.Additions, th.Deletions
	}
	additions = max(0, additions)
	deletions = max(0, deletions)

	countText := m.TimelineFilesChangedCount(fileCount)
	a11yLabel := formatDiffSummaryA11yLabel(countText, additions, deletions)

	ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
		btn := ui.ButtonBase(c.Key("chip-files-changed")).
			Role(ui.RoleButton).
			Label(a11yLabel).
			KeepFocus().
			TabStop(false).
			Height(assistantMetaRowH+Space1).
			Padding(0, SpaceTight).
			Margin(0, 0, 0, -SpaceTight).
			Radius(RadiusSM).
			Gap(SpaceTight).
			AlignItems(ui.Center).
			Cursor(ui.CursorPointer).
			Transition(transitionInteractiveColors())

		hovered := btn.Hovered()
		labelCol := t.TextMuted
		switch {
		case btn.Pressed():
			btn.Background(spec.Tokens.MenuSelectedBg)
			labelCol = t.Text
		case hovered:
			btn.Background(t.SurfaceHover)
			labelCol = t.Text
		default:
			btn.Background(spec.Transparent)
		}

		btn.Children(func() {
			ui.Text(c, countText).
				FontSize(12).
				FontFeatures("tnum").
				SingleLine().
				TextColor(labelCol)
			// Either side is omitted when it is zero ("+64" alone, no "-0").
			if additions > 0 {
				ui.Text(c, "+"+formatDiffCountWithCommas(additions)).
					FontSize(12).
					FontFeatures("tnum").
					SingleLine().
					Shrink(0).
					TextColor(spec.BadgeAddition)
			}
			if deletions > 0 {
				ui.Text(c, "-"+formatDiffCountWithCommas(deletions)).
					FontSize(12).
					FontFeatures("tnum").
					SingleLine().
					Shrink(0).
					TextColor(spec.BadgeDeletion)
			}
			ui.Text(c, "›").
				FontSize(12).
				SingleLine().
				Shrink(0).
				TextColor(labelCol)
		})

		if btn.Clicked() {
			app.rightPanelOpen = true
			app.rightTab = rightTabDiff
		}
	})
}

// formatDiffSummaryA11yLabel builds the accessible label for the diff summary
// button, omitting any zero side so screen readers match the visible text.
func formatDiffSummaryA11yLabel(countText string, additions, deletions int) string {
	parts := make([]string, 0, 4)
	parts = append(parts, countText)
	if additions > 0 {
		parts = append(parts, "+"+formatDiffCountWithCommas(additions))
	}
	if deletions > 0 {
		parts = append(parts, "-"+formatDiffCountWithCommas(deletions))
	}
	parts = append(parts, "→")
	return strings.Join(parts, " ")
}

// formatDiffCountWithCommas formats a non-negative integer with ASCII comma
// thousands separators (e.g. 1499 -> "1,499", 0 -> "0").
func formatDiffCountWithCommas(n int) string {
	if n < 0 {
		n = 0
	}
	s := strconv.Itoa(n)
	if len(s) <= 3 {
		return s
	}
	var b strings.Builder
	b.Grow(len(s) + (len(s)-1)/3)
	rem := len(s) % 3
	if rem == 0 {
		rem = 3
	}
	b.WriteString(s[:rem])
	for i := rem; i < len(s); i += 3 {
		b.WriteByte(',')
		b.WriteString(s[i : i+3])
	}
	return b.String()
}
