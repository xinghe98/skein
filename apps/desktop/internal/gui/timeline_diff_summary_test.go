package gui

import (
	"fmt"
	"image"
	"image/color"
	"strings"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/apps/desktop/locales"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestFormatDiffCountWithCommas(t *testing.T) {
	cases := []struct {
		in   int
		want string
	}{
		{-5, "0"},
		{0, "0"},
		{7, "7"},
		{138, "138"},
		{999, "999"},
		{1000, "1,000"},
		{1499, "1,499"},
		{12345, "12,345"},
		{123456, "123,456"},
		{1234567, "1,234,567"},
	}
	for _, tc := range cases {
		if got := formatDiffCountWithCommas(tc.in); got != tc.want {
			t.Errorf("formatDiffCountWithCommas(%d) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestTimelineFilesChangedCountLocales(t *testing.T) {
	en := locales.In("en-US")
	zh := locales.In("zh-CN")

	if got := en.TimelineFilesChangedCount(0); got != "0 files changed" {
		t.Fatalf("en-US(0) = %q, want %q", got, "0 files changed")
	}
	if got := en.TimelineFilesChangedCount(1); got != "1 file changed" {
		t.Fatalf("en-US(1) = %q, want %q", got, "1 file changed")
	}
	if got := en.TimelineFilesChangedCount(21); got != "21 files changed" {
		t.Fatalf("en-US(21) = %q, want %q", got, "21 files changed")
	}
	if got := zh.TimelineFilesChangedCount(0); got != "0 个文件变更" {
		t.Fatalf("zh-CN(0) = %q, want %q", got, "0 个文件变更")
	}
	if got := zh.TimelineFilesChangedCount(1); got != "1 个文件变更" {
		t.Fatalf("zh-CN(1) = %q, want %q", got, "1 个文件变更")
	}
	if got := zh.TimelineFilesChangedCount(21); got != "21 个文件变更" {
		t.Fatalf("zh-CN(21) = %q, want %q", got, "21 个文件变更")
	}
}

func TestTimelineDiffSummaryCompactColoredInlineAndBilingual(t *testing.T) {
	for _, tc := range []struct {
		name      string
		locale    string
		theme     string
		wantCount string
	}{
		{"en-US/dark", "en-US", "Skein Dark", "21 files changed"},
		{"zh-CN/light", "zh-CN", "Dusk Light", "21 个文件变更"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := New(Options{
				Headless:      true,
				InitialLocale: tc.locale,
			})
			defer app.Close()

			if !app.selectThemeByName(tc.theme) {
				t.Fatalf("failed to select theme %q", tc.theme)
			}

			// Configure active thread with 21 changed files and large comma-grouped counts
			// (+1,499 / -7) to verify Codex Desktop–style inline colored rendering.
			app.rightPanelOpen = false
			app.rightTab = rightTabPlan
			th := app.activeThread()
			if th == nil {
				t.Fatal("expected active smoke thread")
			}
			th.Additions = 1499
			th.Deletions = 7
			var chipMsg *timelineMessage
			for _, msg := range th.Messages {
				if msg.ShowFilesChip {
					chipMsg = msg
				}
			}
			if chipMsg == nil {
				t.Fatal("expected smoke assistant message with ShowFilesChip")
			}
			// The summary reads the message's own diff snapshot (S5): a different
			// live app.diffFiles (another worktree) must not leak into it.
			chipMsg.FilesChanged, chipMsg.DiffAdd, chipMsg.DiffDel = 21, 1499, 7
			files := make([]protocol.DiffFileStat, 3)
			for i := range files {
				files[i] = protocol.DiffFileStat{
					Path:      fmt.Sprintf("internal/pkg/file_%02d.go", i+1),
					Additions: 71,
					Deletions: 0,
				}
			}
			app.diffFiles = files

			tt := ui.NewTester(app.View, 1380, 860)

			// 1. Accessible RoleButton preserves full localized chip label and is compact inline
			//    (width strictly much smaller than the 760px chat column).
			wantA11yLabel := locales.In(tc.locale).TimelineFilesChangedChip(21, 1499, 7)
			acc, ok := tt.AccessByRole(ui.RoleButton, wantA11yLabel)
			if !ok {
				t.Fatalf("missing RoleButton %q; access=%+v", wantA11yLabel, tt.AccessAll())
			}
			if acc.Bounds.W <= 0 || acc.Bounds.W >= 360 {
				t.Fatalf("expected compact inline width strictly < 360px (well under 760px chat column), got bounds=%+v", acc.Bounds)
			}
			if acc.Bounds.H <= 0 || acc.Bounds.H > 40 {
				t.Fatalf("expected compact single-line height <= 40px, got bounds=%+v", acc.Bounds)
			}

			// 2. Rendered inline text children match Codex Desktop format (no legacy '▤ ' prefix).
			for _, wantText := range []string{tc.wantCount, "+1,499", "-7", "›"} {
				if !tt.HasText(wantText) {
					t.Fatalf("locale %s missing inline diff text %q; texts=%v", tc.locale, wantText, tt.Texts())
				}
			}
			for _, txt := range tt.Texts() {
				if strings.Contains(txt, "▤") {
					t.Fatalf("unexpected legacy '▤' button glyph still rendered: %q", txt)
				}
			}

			// 3. Verify semantic colored rendering of +1,499 (green BadgeAddition) and -7 (red BadgeDeletion).
			addRect, ok := tt.Find("+1,499")
			if !ok {
				t.Fatalf("could not locate bounds for +1,499")
			}
			delRect, ok := tt.Find("-7")
			if !ok {
				t.Fatalf("could not locate bounds for -7")
			}
			spec := app.currentTheme()
			img := tt.Image()
			if !rectHasDominantColorCloseTo(img, addRect, spec.BadgeAddition) {
				t.Fatalf("expected +1,499 pixels inside %+v to match BadgeAddition (%+v)", addRect, spec.BadgeAddition.SRGB())
			}
			if !rectHasDominantColorCloseTo(img, delRect, spec.BadgeDeletion) {
				t.Fatalf("expected -7 pixels inside %+v to match BadgeDeletion (%+v)", delRect, spec.BadgeDeletion.SRGB())
			}

			// 4. Verify borderless transparent resting surface (padding corner matches surrounding
			//    chat background) and subtle hover tint on pointer hover.
			restInside := img.RGBAAt(int(acc.Bounds.X)+1, int(acc.Bounds.Y)+1)
			restOutside := img.RGBAAt(int(acc.Bounds.X+acc.Bounds.W)+12, int(acc.Bounds.Y+acc.Bounds.H/2))
			if restInside != restOutside {
				t.Fatalf("expected transparent borderless resting surface matching chat bg; inside=%+v outside=%+v", restInside, restOutside)
			}
			restSnap := cloneRGBA(img)
			tt.MoveTo(ui.Point{X: acc.Bounds.X + acc.Bounds.W/2, Y: acc.Bounds.Y + acc.Bounds.H/2})
			hoverImg := tt.Image()
			if !rectPixelsChanged(restSnap, hoverImg, acc.Bounds) {
				t.Fatalf("expected hover tint / ink highlight inside chip bounds %+v", acc.Bounds)
			}

			// 5. Verify clicking opens the right review panel on the Diff tab without
			//    disturbing Vim NORMAL mode or IME state.
			if app.Vim().Mode() != vim.ModeNormal || app.Vim().InputMethodEnabled() {
				t.Fatalf("precondition failed: want ModeNormal with IME off, got mode=%s ime=%v",
					app.Vim().Mode(), app.Vim().InputMethodEnabled())
			}
			tt.ClickAt(ui.Point{X: acc.Bounds.X + acc.Bounds.W/2, Y: acc.Bounds.Y + acc.Bounds.H/2})
			if !app.rightPanelOpen {
				t.Fatal("clicking chip-files-changed must open the right review panel")
			}
			if app.rightTab != rightTabDiff {
				t.Fatalf("clicking chip-files-changed must select rightTabDiff (%d), got %d", rightTabDiff, app.rightTab)
			}
			if app.Vim().Mode() != vim.ModeNormal {
				t.Fatalf("clicking chip-files-changed must preserve Vim NORMAL mode, got %s", app.Vim().Mode())
			}
			if app.Vim().InputMethodEnabled() {
				t.Fatal("clicking chip-files-changed must not enable IME while in NORMAL mode")
			}
			if active, noIME := tt.TextInputActive(); !active || !noIME {
				t.Fatalf("expected OS text input active with NoInputMethod=true after click, got active=%v noIME=%v", active, noIME)
			}
		})
	}
}

func TestTimelineDiffSummaryZeroFilesGraceful(t *testing.T) {
	app := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
	})
	defer app.Close()

	th := app.activeThread()
	if th == nil {
		t.Fatal("expected active smoke thread")
	}
	th.Additions = 1499
	th.Deletions = 0
	app.diffFiles = nil
	for _, msg := range th.Messages {
		if msg.ShowFilesChip {
			msg.FilesChanged, msg.DiffAdd, msg.DiffDel = 0, 1499, 0
		}
	}

	tt := ui.NewTester(app.View, 1380, 860)

	if tt.HasText("0 files changed") {
		t.Fatalf("zero-file summary must not show \"0 files changed\"; texts=%v", tt.Texts())
	}
	for _, want := range []string{"+1,499", "›"} {
		if !tt.HasText(want) {
			t.Fatalf("zero-file summary missing %q; texts=%v", want, tt.Texts())
		}
	}
	// A zero side is omitted entirely (no "-0").
	if tt.HasText("-0") {
		t.Fatalf("zero deletions must be omitted from the diff summary; texts=%v", tt.Texts())
	}
	wantLabel := "+1,499 →"
	if _, ok := tt.AccessByRole(ui.RoleButton, wantLabel); !ok {
		t.Fatalf("missing accessible RoleButton %q when diffFiles is empty", wantLabel)
	}
}

func TestTimelineDiffSummaryWCAGAAContrastAllBuiltinThemes(t *testing.T) {
	const minAA = 4.5
	for _, spec := range BuiltinThemes() {
		u := spec.UI
		tok := spec.Tokens
		pairs := []struct {
			name string
			fg   s.Color
			bg   s.Color
		}{
			{"LabelMuted/Background", u.TextMuted, u.Background},
			{"LabelMuted/CardBg", u.TextMuted, tok.CardBg},
			{"LabelHover/SurfaceHover", u.Text, u.SurfaceHover},
			{"Addition/Background", spec.BadgeAddition, u.Background},
			{"Addition/CardBg", spec.BadgeAddition, tok.CardBg},
			{"Addition/SurfaceHover", spec.BadgeAddition, u.SurfaceHover},
			{"Deletion/Background", spec.BadgeDeletion, u.Background},
			{"Deletion/CardBg", spec.BadgeDeletion, tok.CardBg},
			{"Deletion/SurfaceHover", spec.BadgeDeletion, u.SurfaceHover},
		}
		for _, p := range pairs {
			if ratio := ContrastRatio(p.fg, p.bg); ratio < minAA {
				t.Errorf("theme %q %s failed WCAG AA: %.2f:1 < %.1f:1", spec.Name, p.name, ratio, minAA)
			}
		}
	}
}

func rectHasDominantColorCloseTo(img *image.RGBA, r ui.Rect, target s.Color) bool {
	if img == nil {
		return false
	}
	want := target.SRGB()
	b := img.Bounds()
	x0 := max(b.Min.X, int(r.X)-1)
	y0 := max(b.Min.Y, int(r.Y)-1)
	x1 := min(b.Max.X, int(r.X+r.W)+2)
	y1 := min(b.Max.Y, int(r.Y+r.H)+2)

	bestDist := 1 << 30
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			px := img.RGBAAt(x, y)
			d := colorDistSq(px, want)
			if d < bestDist {
				bestDist = d
			}
		}
	}
	// Anti-aliased font strokes reach near the target RGB on glyph stems.
	return bestDist <= 38*38*3
}

func colorDistSq(a color.RGBA, b s.Color) int {
	dr := int(a.R) - int(b.R)
	dg := int(a.G) - int(b.G)
	db := int(a.B) - int(b.B)
	return dr*dr + dg*dg + db*db
}

func rectPixelsChanged(before, after *image.RGBA, r ui.Rect) bool {
	if before == nil || after == nil {
		return false
	}
	b := before.Bounds().Intersect(after.Bounds())
	x0 := max(b.Min.X, int(r.X))
	y0 := max(b.Min.Y, int(r.Y))
	x1 := min(b.Max.X, int(r.X+r.W))
	y1 := min(b.Max.Y, int(r.Y+r.H))
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			if before.RGBAAt(x, y) != after.RGBAAt(x, y) {
				return true
			}
		}
	}
	return false
}
