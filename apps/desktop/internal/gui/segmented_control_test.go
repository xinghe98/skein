package gui

import (
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/internal/vim"
)

func TestShouldUseSegmentedTrackHeuristic(t *testing.T) {
	cases := []struct {
		name string
		opts []segmentedOption
		want bool
	}{
		{
			name: "empty",
			opts: nil,
			want: false,
		},
		{
			name: "single option uses chip",
			opts: []segmentedOption{{ID: "only", Label: "Only"}},
			want: false,
		},
		{
			name: "two option preset uses track",
			opts: []segmentedOption{
				{ID: "qwerty", Label: "qwerty-hjkl"},
				{ID: "colemak", Label: "colemak-neui"},
			},
			want: true,
		},
		{
			name: "three option zh-CN IME mode uses track",
			opts: []segmentedOption{
				{ID: "remember", Label: "按会话记忆"},
				{ID: "off_on_normal", Label: "切回 NORMAL 关闭"},
				{ID: "always_off", Label: "始终关闭"},
			},
			want: true,
		},
		{
			name: "five short editor presets use track",
			opts: []segmentedOption{
				{ID: "nvim", Label: "nvim"},
				{ID: "cursor", Label: "cursor"},
				{ID: "code", Label: "code"},
				{ID: "zed", Label: "zed"},
				{ID: "hx", Label: "hx"},
			},
			want: true,
		},
		{
			name: "six sidebar view modes wrap as chips",
			opts: []segmentedOption{
				{ID: "projects", Label: "Projects"},
				{ID: "attention", Label: "Attention"},
				{ID: "status", Label: "Status"},
				{ID: "host", Label: "Host"},
				{ID: "harness", Label: "Harness"},
				{ID: "recent", Label: "Recent"},
			},
			want: false,
		},
		{
			name: "five overly long labels fall back to chips",
			opts: []segmentedOption{
				{ID: "a", Label: "Auto Default"},
				{ID: "b", Label: "Antigravity"},
				{ID: "c", Label: "Claude Code"},
				{ID: "d", Label: "OpenAI Codex"},
				{ID: "e", Label: "Gemini CLI"},
			},
			want: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := shouldUseSegmentedTrack(tc.opts); got != tc.want {
				t.Fatalf("shouldUseSegmentedTrack(%+v) = %v, want %v", tc.opts, got, tc.want)
			}
		})
	}
}

func hasAccentPixelsInRect(img *image.RGBA, r ui.Rect, accent style.Color, tol int) bool {
	bounds := img.Bounds()
	x0 := max(bounds.Min.X, int(math.Floor(float64(r.X)))-1)
	x1 := min(bounds.Max.X-1, int(math.Ceil(float64(r.X+r.W)))+1)
	y0 := max(bounds.Min.Y, int(math.Floor(float64(r.Y)))-1)
	y1 := min(bounds.Max.Y-1, int(math.Ceil(float64(r.Y+r.H)))+1)
	for y := y0; y <= y1; y++ {
		for x := x0; x <= x1; x++ {
			if colorCloseRGBA(img.RGBAAt(x, y), accent, tol) {
				return true
			}
		}
	}
	return false
}

func dumpPreviewPNG(t *testing.T, dir, name string, img *image.RGBA) {
	t.Helper()
	if strings.TrimSpace(dir) == "" || img == nil {
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
	outPath := filepath.Join(dir, name)
	f, err := os.Create(outPath)
	if err != nil {
		t.Fatalf("create %s: %v", outPath, err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatalf("encode %s: %v", outPath, err)
	}
}

// TestSegmentedControlTrackAndChipVisualParityAllSixBuiltinThemes verifies that:
//   - Single-row segmented controls render inside a recessed SliderTrackBg well
//     with a floating neutral thumb (Surface on light, SurfaceHover on dark) and
//     ZERO Accent box borders or bottom underline bars.
//   - Multi-row wrapping segmented controls (e.g. 6-mode Sidebar View) fall back
//     to flat neutral chips (SliderTrackBg on light, SurfaceHover on dark) with
//     ZERO Accent borders or underline bars and 0px height jitter on selection switch.
//   - Both modes satisfy WCAG 2.1 AA contrast and zero reactive hygiene issues
//     across all 6 built-in themes, and animate cleanly under EnableMotion.
func TestSegmentedControlTrackAndChipVisualParityAllSixBuiltinThemes(t *testing.T) {
	builtins := BuiltinThemes()
	if len(builtins) != 6 {
		t.Fatalf("expected 6 built-in themes, got %d", len(builtins))
	}
	previewDir := os.Getenv("SKEIN_SEG_PREVIEW_DIR")

	for ti, spec := range builtins {
		t.Run(spec.Name, func(t *testing.T) {
			app := New(Options{
				Headless:      true,
				EnableMotion:  true,
				InitialLocale: "zh-CN",
			})
			defer app.Close()
			app.themeIdx = ti
			app.openSettings(settingsPageShortcuts)

			baseNow := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
			tt := ui.NewTesterWith(app.View, 1240, 820, ui.TesterOptions{Now: baseNow})
			settleTesterIdle(t, tt, "shortcuts-open")

			// 1. Track mode (Shortcuts -> IME Memory Mode, 3 zh-CN options).
			activeIME, okAct := tt.AccessByRole(ui.RoleRadio, app.msgs().SettingsIMERemember())
			inactiveIME, okInact := tt.AccessByRole(ui.RoleRadio, app.msgs().SettingsIMEAlwaysOff())
			if !okAct || !okInact || !activeIME.Checked || inactiveIME.Checked {
				t.Fatalf("[%s] unexpected IME radio state: active=(%v,%+v) inactive=(%v,%+v)",
					spec.Name, okAct, activeIME, okInact, inactiveIME)
			}
			if math.Abs(float64(activeIME.Bounds.H-inactiveIME.Bounds.H)) > 0.5 {
				t.Fatalf("[%s] track segment height mismatch: active=%.1f inactive=%.1f",
					spec.Name, activeIME.Bounds.H, inactiveIME.Bounds.H)
			}
			if math.Abs(float64(activeIME.Bounds.Y-inactiveIME.Bounds.Y)) > 0.5 {
				t.Fatalf("[%s] track segments must stay on a single row: activeY=%.1f inactiveY=%.1f",
					spec.Name, activeIME.Bounds.Y, inactiveIME.Bounds.Y)
			}

			imgShortcuts := tt.Image()
			if previewDir != "" && (spec.Name == "Dusk Light" || spec.Name == "Dusk Dark" || spec.Name == "Skein Dark" || spec.Name == "Everforest") {
				slug := strings.ToLower(strings.ReplaceAll(spec.Name, " ", "-"))
				dumpPreviewPNG(t, previewDir, "shortcuts-"+slug+".png", imgShortcuts)
			}

			wantThumb := spec.UI.Surface
			if spec.Dark {
				wantThumb = spec.UI.SurfaceHover
			}
			activeBg := sampleDominantBackground(imgShortcuts, activeIME.Bounds)
			if !colorCloseRGBA(activeBg, wantThumb, 4) {
				t.Fatalf("[%s] active track thumb bg=%+v, want neutral thumb (%d,%d,%d)",
					spec.Name, activeBg, wantThumb.R, wantThumb.G, wantThumb.B)
			}
			inactiveBg := sampleDominantBackground(imgShortcuts, inactiveIME.Bounds)
			if !colorCloseRGBA(inactiveBg, spec.Tokens.SliderTrackBg, 4) {
				t.Fatalf("[%s] inactive track segment bg=%+v, want SliderTrackBg (%d,%d,%d)",
					spec.Name, inactiveBg, spec.Tokens.SliderTrackBg.R, spec.Tokens.SliderTrackBg.G, spec.Tokens.SliderTrackBg.B)
			}
			if hasAccentPixelsInRect(imgShortcuts, activeIME.Bounds, spec.UI.Accent, 14) {
				t.Fatalf("[%s] active track segment must NOT draw an Accent border or bottom bar", spec.Name)
			}
			if ratio := ContrastRatio(spec.UI.Text, rgbaToStyleColor(activeBg)); ratio < 4.5 {
				t.Errorf("[%s] active track Text/thumb contrast %.2f < 4.5", spec.Name, ratio)
			}
			if ratio := ContrastRatio(spec.UI.TextMuted, rgbaToStyleColor(inactiveBg)); ratio < 4.5 {
				t.Errorf("[%s] inactive track TextMuted/track contrast %.2f < 4.5", spec.Name, ratio)
			}

			// Clicking another option in the track slides the thumb cleanly and settles idle.
			tt.ClickAt(ui.Point{
				X: inactiveIME.Bounds.X + inactiveIME.Bounds.W*0.5,
				Y: inactiveIME.Bounds.Y + inactiveIME.Bounds.H*0.5,
			})
			if !tt.FrameRequested() {
				t.Fatalf("[%s] expected track thumb Match animation pending after click", spec.Name)
			}
			tt.Advance(40 * time.Millisecond)
			midTrackImg := cloneRGBA(tt.Image())
			settleTesterIdle(t, tt, "ime-switch")
			settledTrackImg := tt.Image()
			if imageRGBAEqual(midTrackImg, settledTrackImg) {
				t.Fatalf("[%s] expected track thumb pixels to progress from 40ms to settled", spec.Name)
			}
			switchedAct, okSw := tt.AccessByRole(ui.RoleRadio, app.msgs().SettingsIMEAlwaysOff())
			if !okSw || !switchedAct.Checked {
				t.Fatalf("[%s] expected AlwaysOff selected after click; ok=%v acc=%+v", spec.Name, okSw, switchedAct)
			}
			if math.Abs(float64(switchedAct.Bounds.H-inactiveIME.Bounds.H)) > 0.5 {
				t.Fatalf("[%s] track segment height jittered after select: %.1f -> %.1f",
					spec.Name, inactiveIME.Bounds.H, switchedAct.Bounds.H)
			}

			// 2. Wrapped chip fallback mode (Keymap Recorder modal: 6 modes & 9 contexts).
			app.openKeymapRecorder(keymapEditorRow{
				ActionID: "vim.sidebar.toggle",
				Bound:    true,
				Binding:  vim.EffectiveBinding{Mode: vim.ModeNormal, Context: vim.CtxGlobal},
			}, false)
			tt.Frame()
			settleTesterIdle(t, tt, "keymap-recorder-open")

			normalChip, okNorm := tt.AccessByRole(ui.RoleRadio, string(vim.ModeNormal))
			insertChip, okIns := tt.AccessByRole(ui.RoleRadio, string(vim.ModeInsert))
			if !okNorm || !okIns || !normalChip.Checked || insertChip.Checked {
				t.Fatalf("[%s] unexpected keymap-rec-mode chip state: normal=(%v,%+v) insert=(%v,%+v)",
					spec.Name, okNorm, normalChip, okIns, insertChip)
			}
			if math.Abs(float64(normalChip.Bounds.H-insertChip.Bounds.H)) > 0.5 {
				t.Fatalf("[%s] chip height mismatch: active=%.1f inactive=%.1f",
					spec.Name, normalChip.Bounds.H, insertChip.Bounds.H)
			}

			imgChips := tt.Image()
			if previewDir != "" && (spec.Name == "Dusk Light" || spec.Name == "Skein Dark") {
				slug := strings.ToLower(strings.ReplaceAll(spec.Name, " ", "-"))
				dumpPreviewPNG(t, previewDir, "chips-"+slug+".png", imgChips)
			}

			wantChipFill := spec.Tokens.SliderTrackBg
			if spec.Dark {
				wantChipFill = spec.UI.SurfaceHover
			}
			chipActBg := sampleDominantBackground(imgChips, normalChip.Bounds)
			if !colorCloseRGBA(chipActBg, wantChipFill, 4) {
				t.Fatalf("[%s] active chip bg=%+v, want neutral chip fill (%d,%d,%d)",
					spec.Name, chipActBg, wantChipFill.R, wantChipFill.G, wantChipFill.B)
			}
			chipInactBg := sampleDominantBackground(imgChips, insertChip.Bounds)
			if !colorCloseRGBA(chipInactBg, spec.UI.Surface, 4) {
				t.Fatalf("[%s] inactive chip bg=%+v, want Surface (%d,%d,%d)",
					spec.Name, chipInactBg, spec.UI.Surface.R, spec.UI.Surface.G, spec.UI.Surface.B)
			}
			if hasAccentPixelsInRect(imgChips, normalChip.Bounds, spec.UI.Accent, 14) {
				t.Fatalf("[%s] active wrapped chip must NOT draw an Accent border or bottom bar", spec.Name)
			}
			if ratio := ContrastRatio(spec.UI.Text, rgbaToStyleColor(chipActBg)); ratio < 4.5 {
				t.Errorf("[%s] active chip Text/bg contrast %.2f < 4.5", spec.Name, ratio)
			}

			// Click INSERT chip and confirm 0px height jitter and smooth selection change.
			tt.ClickAt(ui.Point{
				X: insertChip.Bounds.X + insertChip.Bounds.W*0.5,
				Y: insertChip.Bounds.Y + insertChip.Bounds.H*0.5,
			})
			settleTesterIdle(t, tt, "keymap-recorder-mode-switch")
			insertAfter, okInsAfter := tt.AccessByRole(ui.RoleRadio, string(vim.ModeInsert))
			if !okInsAfter || !insertAfter.Checked {
				t.Fatalf("[%s] expected INSERT chip checked after click; ok=%v acc=%+v", spec.Name, okInsAfter, insertAfter)
			}
			if math.Abs(float64(insertAfter.Bounds.H-insertChip.Bounds.H)) > 0.5 {
				t.Fatalf("[%s] chip height jittered on select: %.1f -> %.1f",
					spec.Name, insertChip.Bounds.H, insertAfter.Bounds.H)
			}

			assertZeroReactiveHygiene(t, tt, "segmented-"+spec.Name)
		})
	}
}
