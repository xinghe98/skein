package gui

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
)

// renderTimelineDiffSummary renders a compact, borderless Codex Desktop–style
// inline diff summary ("21 files changed  +1,499  -0  ›") beneath an assistant
// timeline message. Clicking it opens the right review panel to the Diff tab.
func (app *App) renderTimelineDiffSummary(c *ui.Context, spec ThemeSpec, th *threadItem) {
	if th == nil {
		return
	}
	t := c.Theme()
	m := app.msgs()

	fileCount := len(app.diffFiles)
	additions := max(0, th.Additions)
	deletions := max(0, th.Deletions)

	countText := m.TimelineFilesChangedCount(fileCount)
	addText := "+" + formatDiffCountWithCommas(additions)
	delText := "-" + formatDiffCountWithCommas(deletions)

	ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
		btn := ui.ButtonBase(c.Key("chip-files-changed")).
			Role(ui.RoleButton).
			Label(m.TimelineFilesChangedChip(fileCount, additions, deletions)).
			KeepFocus().
			TabStop(false).
			Padding(SpaceHair+1, SpaceTight).
			Radius(RadiusSM).
			Gap(SpaceTight).
			AlignItems(ui.Center).
			Cursor(ui.CursorPointer).
			Transition(transitionInteractiveColors())

		hovered := btn.Hovered()
		bg := spec.Transparent
		labelCol := t.TextMuted
		if hovered {
			bg = t.SurfaceHover
			labelCol = t.Text
		}
		btn.Background(bg)

		btn.Children(func() {
			countEl := ui.Text(c, countText).
				FontSize(12).
				SingleLine().
				TextColor(labelCol)
			if hovered {
				countEl.Underline()
			}
			ui.Text(c, addText).
				FontSize(12).
				Bold().
				SingleLine().
				Shrink(0).
				TextColor(spec.BadgeAddition)
			ui.Text(c, delText).
				FontSize(12).
				Bold().
				SingleLine().
				Shrink(0).
				TextColor(spec.BadgeDeletion)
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
