package gui

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Shared geometry for the fixed-row composer popover lists (Worktree and
// Model pickers, signoff 5.3). Rows are a fixed popoverListRowH tall, so
// whether a list overflows its MaxHeight is a pure function of the row count:
// no previous-frame scroll state, no font-scale guessing, no one-frame jump.
const (
	popoverListRowH   float32 = 32
	popoverListGap    float32 = SpaceHair
	popoverListTrackW float32 = 8
	// popoverEdgeInset is the single right-edge token shared by the search
	// field, the list's trailing column and the effort slider's end stop.
	popoverEdgeInset float32 = Space2
)

// fixedListOverflows reports whether n rows of height rowH separated by gap
// exceed maxH: n*rowH + (n-1)*gap > maxH.
func fixedListOverflows(n int, rowH, gap, maxH float32) bool {
	if n <= 0 || maxH <= 0 {
		return false
	}
	total := float32(n)*rowH + float32(n-1)*gap
	return total > maxH
}

// popoverScrollbarStyle is the slim overlay scrollbar used by every
// composer popover list. Uses symbolic Palette tokens so it follows live
// theme changes automatically without needing a reactive binding.
func popoverScrollbarStyle(_ *ui.Theme) ui.ScrollbarStyle {
	return ui.ScrollbarStyle{
		TrackWidth: popoverListTrackW,
		ThumbWidth: 4,
		MinLength:  24,
		Thumb:      s.Palette.TextMuted.Alpha(0.30),
		Hover:      s.Palette.TextMuted.Alpha(0.52),
		Active:     s.Palette.TextMuted.Alpha(0.72),
	}
}

// popoverListRightInset reserves a right gutter for the scrollbar track only
// when the list actually overflows, so short lists stay flush and centered.
func popoverListRightInset(overflow bool) float32 {
	if overflow {
		return popoverListTrackW + SpaceHair
	}
	return 0
}
