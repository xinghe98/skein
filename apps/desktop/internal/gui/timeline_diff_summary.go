package gui

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// renderTimelineDiffSummary renders a compact, borderless Codex Desktop–style
// inline diff summary ("21 files changed  +1,499  ›") beneath an assistant
// timeline message. Counts come from the message's own diff snapshot (set in
// pool_bridge when the reply was projected), never from the live app.diffFiles
// of whatever worktree is active now. Clicking opens the Diff tab.
func (app *App) renderTimelineDiffSummary(_ ThemeSpec, th *threadItem, msg *timelineMessage) {
	if th == nil || msg == nil || !app.threadIsGit(th) {
		return
	}
	ui.Row().Style(style.Width(style.Fill), style.Align(style.Center)).Children(func() {
		app.renderTimelineDiffSummaryChip(th, msg, true)
	})
}

func (app *App) renderTimelineDiffSummaryChip(th *threadItem, msg *timelineMessage, leading bool) {
	if th == nil || msg == nil || !app.threadIsGit(th) {
		return
	}

	diffStats := func() (fileCount, additions, deletions int) {
		fileCount, additions, deletions = msg.FilesChanged, msg.DiffAdd, msg.DiffDel
		if fileCount == 0 && additions == 0 && deletions == 0 {
			// Legacy snapshot without per-message stats: fall back to thread totals.
			additions, deletions = th.Additions, th.Deletions
		}
		additions = max(0, additions)
		deletions = max(0, deletions)
		return fileCount, additions, deletions
	}

	mutedToInk := style.Of(
		style.TextColor(style.Palette.TextMuted),
		style.GroupHover(style.TextColor(style.Palette.Text)),
		style.GroupPressed(style.TextColor(style.Palette.Text)),
	)

	btnAttrs := []style.Attr{
		style.Height(assistantMetaRowH + Space1),
		style.Padding(0, SpaceTight),
		style.Radius(RadiusSM),
		style.Gap(SpaceTight),
		style.Align(style.Center),
		style.Cursor(style.CursorPointer),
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
	if leading {
		btnAttrs = append(btnAttrs, style.Margin(0, 0, 0, -SpaceTight))
	}

	btn := ui.ButtonBase().Key(fmt.Sprintf("chip-files-changed-%d", msg.ID)).
		Role(ui.RoleButton).
		Group().
		Label(func() string {
			app.timelineRev.Get()
			app.themeRev.Get()
			fc, add, del := diffStats()
			if fc == 0 {
				return formatDiffSummaryZeroFilesA11yLabel(app.msgs().TimelineDiffNoFilesChanged(add, del), add, del)
			}
			return formatDiffSummaryA11yLabel(app.msgs().TimelineFilesChangedCount(fc), add, del)
		}).
		KeepFocus().
		TabStop(false).
		Style(btnAttrs...)

	btn.Children(func() {
		ui.Show(func() bool {
			app.timelineRev.Get()
			fc, _, _ := diffStats()
			return fc > 0
		}, func() {
			ui.Text(func() string {
				app.timelineRev.Get()
				app.themeRev.Get()
				fc, _, _ := diffStats()
				return app.msgs().TimelineFilesChangedCount(fc)
			}).Style(style.FontSize(12), style.FontFeatures("tnum"), style.SingleLine(true), mutedToInk)
		})
		ui.Show(func() bool {
			app.timelineRev.Get()
			fc, add, del := diffStats()
			return fc == 0 && add == 0 && del == 0
		}, func() {
			ui.Text(func() string {
				app.timelineRev.Get()
				app.themeRev.Get()
				return strings.TrimSpace(strings.TrimSuffix(app.msgs().TimelineDiffNoFilesChanged(0, 0), "→"))
			}).Style(style.FontSize(12), style.FontFeatures("tnum"), style.SingleLine(true), mutedToInk)
		})

		// Either side is omitted when it is zero ("+64" alone, no "-0").
		ui.Show(func() bool {
			app.timelineRev.Get()
			_, add, _ := diffStats()
			return add > 0
		}, func() {
			ui.Text(func() string {
				app.timelineRev.Get()
				_, add, _ := diffStats()
				return "+" + formatDiffCountWithCommas(add)
			}).Style(
				style.FontSize(12),
				style.FontFeatures("tnum"),
				style.SingleLine(true),
				style.NoShrink(true),
				style.TextColor(func() style.Color {
					app.themeRev.Get()
					return app.currentTheme().BadgeAddition
				}),
			)
		})
		ui.Show(func() bool {
			app.timelineRev.Get()
			_, _, del := diffStats()
			return del > 0
		}, func() {
			ui.Text(func() string {
				app.timelineRev.Get()
				_, _, del := diffStats()
				return "-" + formatDiffCountWithCommas(del)
			}).Style(
				style.FontSize(12),
				style.FontFeatures("tnum"),
				style.SingleLine(true),
				style.NoShrink(true),
				style.TextColor(func() style.Color {
					app.themeRev.Get()
					return app.currentTheme().BadgeDeletion
				}),
			)
		})
		ui.Text("›").
			Style(style.FontSize(12), style.SingleLine(true), style.NoShrink(true), mutedToInk)
	})

	btn.OnClick(func() {
		if !app.activeProjectIsGit() {
			return
		}
		app.rightPanelOpen = true
		app.rightTab = rightTabDiff
		app.ensureActiveDiffPatchParsed()
		app.notifyShell()
		app.notifyDiff()
	})
}

// formatDiffSummaryZeroFilesA11yLabel starts from the localized
// TimelineDiffNoFilesChanged(add, del) template and omits any zero side
// ("+0" or "-0") when the other side is non-zero so screen readers match the
// visible diff counts.
func formatDiffSummaryZeroFilesA11yLabel(tpl string, additions, deletions int) string {
	s := tpl
	if additions == 0 && deletions > 0 {
		s = strings.Replace(s, "+0 ", "", 1)
	} else if deletions == 0 && additions > 0 {
		s = strings.Replace(s, " -0", "", 1)
	}
	return strings.TrimSpace(s)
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
