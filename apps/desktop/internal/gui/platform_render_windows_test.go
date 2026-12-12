//go:build windows

package gui

import (
	"image/color"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestWindowsPlatformRenderThemePreservesCanonicalAndDisablesClearType(t *testing.T) {
	builtins := BuiltinThemes()
	if len(builtins) == 0 {
		t.Fatal("BuiltinThemes() returned empty slice")
	}

	wantFont := "Geist, Segoe UI Variable Text, Microsoft YaHei UI, Segoe UI"
	if got := platformDefaultUIFont(); got != wantFont {
		t.Fatalf("platformDefaultUIFont() = %q, want %q", got, wantFont)
	}

	for _, raw := range builtins {
		if raw.UI.Background.A != 255 || raw.UI.Surface.A != 255 || raw.SidebarBg.A != 255 {
			t.Fatalf("canonical theme %q must remain A=255 opaque (bg=%d surface=%d sidebar=%d)",
				raw.Name, raw.UI.Background.A, raw.UI.Surface.A, raw.SidebarBg.A)
		}
		if raw.UI.Font != wantFont {
			t.Fatalf("theme %q UI.Font = %q, want %q", raw.Name, raw.UI.Font, wantFont)
		}

		rt := prepareRenderTheme(raw)
		for _, pair := range []struct {
			name string
			col  uint8
		}{
			{"UI.Background", rt.UI.Background.A},
			{"UI.Surface", rt.UI.Surface.A},
			{"UI.SurfaceHover", rt.UI.SurfaceHover.A},
			{"UI.Accent", rt.UI.Accent.A},
			{"SidebarBg", rt.SidebarBg.A},
			{"HeaderBg", rt.HeaderBg.A},
			{"ComposerBg", rt.ComposerBg.A},
			{"StatusNormal", rt.StatusNormal.A},
			{"Tokens.InsetFrameBg", rt.Tokens.InsetFrameBg.A},
			{"Tokens.CardBg", rt.Tokens.CardBg.A},
			{"Tokens.PopoverBg", rt.Tokens.PopoverBg.A},
			{"Tokens.PrimaryBtnBg", rt.Tokens.PrimaryBtnBg.A},
		} {
			if pair.col != 254 {
				t.Errorf("theme %q render %s alpha = %d, want 254 (grayscale AA surface)", raw.Name, pair.name, pair.col)
			}
		}

		// Text ink tokens stay exact A=255.
		if rt.UI.Text.A != 255 || rt.UI.TextMuted.A != 255 || rt.UI.AccentText.A != 255 {
			t.Errorf("theme %q text ink tokens must remain A=255 (text=%d muted=%d accentText=%d)",
				raw.Name, rt.UI.Text.A, rt.UI.TextMuted.A, rt.UI.AccentText.A)
		}
	}
}

func TestWindowsRenderedShellHasOpaqueBackbufferAndZeroClearTypeFringing(t *testing.T) {
	for _, tc := range []struct {
		name     string
		themeIdx int
		dark     bool
	}{
		{name: "SkeinDark", themeIdx: 0, dark: true},
		{name: "SkeinLight", themeIdx: 3, dark: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := New(Options{Headless: true, InitialLocale: "zh-CN"})
			defer app.Close()
			app.themeIdx = tc.themeIdx

			tt := ui.NewTesterWith(app.View, 1200, 760, ui.TesterOptions{Dark: tc.dark})
			tt.SetScale(1)
			tt.Frame()
			img := tt.Image()
			b := img.Bounds()

			// 1. Every rendered pixel must be 100% opaque (A=255) because skein-root
			// paints the solid canonical backdrop in its Draw hook.
			for y := b.Min.Y; y < b.Max.Y; y += 7 {
				for x := b.Min.X; x < b.Max.X; x += 7 {
					if px := img.RGBAAt(x, y); px.A != 255 {
						t.Fatalf("pixel (%d,%d) alpha = %d, want 255 (opaque backbuffer)", x, y, px.A)
					}
				}
			}

			// 2. Inspect neutral-text sidebar header + search band (y=8..90: "skein"
			// title, "按项目" group selector, and "搜索" search bar — strictly neutral
			// monochrome ink over neutral surface, above the colored identity badges).
			// Under ClearType 3x1 RGB, vertical stems split into cyan (#54A4D9, B-R=133)
			// and orange (#9F5822, R-B=125). Under grayscale AA, every pixel stays near
			// neutral slate (|R-B| <= 30) while still rendering real high-contrast glyphs.
			maxRBDelta := 0
			brightInkPixels := 0
			var worstPx color.RGBA
			worstX, worstY := 0, 0
			bgRef := img.RGBAAt(12, 12)
			for y := 8; y < 90 && y < b.Max.Y; y++ {
				for x := 8; x < 230 && x < b.Max.X; x++ {
					px := img.RGBAAt(x, y)
					delta := absInt(int(px.R) - int(px.B))
					if delta > maxRBDelta {
						maxRBDelta = delta
						worstPx = px
						worstX, worstY = x, y
					}
					if absInt(int(px.G)-int(bgRef.G)) > 60 {
						brightInkPixels++
					}
				}
			}
			if brightInkPixels < 40 {
				t.Fatalf("expected rendered text ink pixels in sidebar header/search band, got only %d", brightInkPixels)
			}
			if maxRBDelta > 35 {
				t.Fatalf("detected ClearType RGB chromatic fringing in neutral sidebar text at (%d,%d): RGBA=%v (|R-B|=%d > 35)",
					worstX, worstY, worstPx, maxRBDelta)
			}
		})
	}
}

// TestWindowsGeistAndCJKFallbackWeightUniformity verifies that Windows DirectWrite
// renders both bundled Geist Latin glyphs and Microsoft YaHei UI CJK fallback glyphs
// with uniform, clean Semibold (600) weight progression over Regular (400).
func TestWindowsGeistAndCJKFallbackWeightUniformity(t *testing.T) {
	if err := EnsureBuiltinFontsRegistered(); err != nil {
		t.Fatalf("EnsureBuiltinFontsRegistered() failed: %v", err)
	}

	measureInk := func(glyph string, weight style.Weight) int {
		bg := style.RGB(255, 255, 255)
		fg := style.RGB(0, 0, 0)
		tt := ui.NewTesterWith(func() {
			c := ui.Current()
			th := *ui.LightTheme()
			th.Background = bg.Alpha(windowsGrayscaleSurfaceAlpha)
			th.Surface = bg.Alpha(windowsGrayscaleSurfaceAlpha)
			th.Text = fg
			th.Font = platformDefaultUIFont()
			c.SetTheme(&th)
			c.Root().Style(style.Background(style.Transparent))
			ui.Box().Style(
				style.Width(style.Fill),
				style.Height(style.Fill),
				style.Padding(6, 6),
			).Draw(func(p *ui.Painter, r ui.Rect) {
				p.Fill(r, bg, 0)
			}).Children(func() {
				ui.Text(glyph).Style(style.FontSize(16), style.FontWeight(weight), style.TextColor(fg))
			})
		}, 40, 40, ui.TesterOptions{Dark: false})
		tt.SetScale(1)
		tt.Frame()
		img := tt.Image()
		b := img.Bounds()
		ink := 0
		for y := b.Min.Y; y < b.Max.Y; y++ {
			for x := b.Min.X; x < b.Max.X; x++ {
				px := img.RGBAAt(x, y)
				ink += 255 - int(px.G)
			}
		}
		return ink
	}

	for _, ch := range []string{"A", "g", "8"} {
		regInk := measureInk(ch, 400)
		semiInk := measureInk(ch, style.Semibold)
		if regInk < 800 {
			t.Fatalf("Latin Geist glyph %q Regular(400) ink = %d, expected rendered glyph", ch, regInk)
		}
		ratio := float64(semiInk) / float64(regInk)
		if ratio < 1.20 {
			t.Errorf("Latin Geist glyph %q Semibold(600) ink ratio = %.2f (regular=%d semibold=%d), want >= 1.20",
				ch, ratio, regInk, semiInk)
		}
	}
	for _, ch := range []string{"无", "行", "放", "新", "差", "环", "联", "会", "话", "预"} {
		regInk := measureInk(ch, 400)
		semiInk := measureInk(ch, style.Semibold)
		if regInk < 800 {
			t.Fatalf("CJK fallback glyph %q Regular(400) ink = %d, expected rendered glyph", ch, regInk)
		}
		ratio := float64(semiInk) / float64(regInk)
		if ratio < 1.10 {
			t.Errorf("CJK fallback glyph %q Semibold(600) ink ratio = %.2f (regular=%d semibold=%d), want >= 1.10",
				ch, ratio, regInk, semiInk)
		}
	}
}

// TestWindowsFlatChromeUsesPureCanvasBackgroundNotInsetFrame guards against the
// regression where skein-root painted InsetFrameBg (#EFEFEF) behind a transparent
// center workspace under Windows integrated titlebars (producing a dingy gray
// center chat canvas darker than the sidebar), and verifies the neutral
// 3-step light surface allocation: Sidebar (#F5F5F5) < Right Inspector (#FAFAFA)
// < Center Chat Canvas (#FEFEFE/#FFFFFF) & Status Bar (#FFFFFF).
func TestWindowsFlatChromeUsesPureCanvasBackgroundNotInsetFrame(t *testing.T) {
	app := New(Options{Headless: true, InitialLocale: "zh-CN"})
	defer app.Close()
	// Dusk Light (index 5)
	app.themeIdx = 5
	app.insetCards = true
	app.rightPanelOpen = true

	tt := ui.NewTesterWith(app.View, 1440, 860, ui.TesterOptions{Dark: false})
	tt.SetScale(1)
	// Simulate Windows integrated titlebar (caption buttons on right, no macOS traffic lights).
	tt.SetTitleBar(ui.TitleBar{Height: 44, Right: 138, Bottom: 44})
	tt.Advance(time.Second)
	tt.Frame()
	img := tt.Image()

	// Sidebar body (x=40, y=500) must be neutral light gray SidebarBg (#F5F5F5 = 245).
	sidebarPx := img.RGBAAt(40, 500)
	// Center chat canvas margin (x=700, y=500) must be bright UI.Background (#FEFEFE = 254).
	centerPx := img.RGBAAt(700, 500)
	// Right inspector panel header blank area (x=1400, y=20) must be soft neutral #FAFAFA (250).
	rightPx := img.RGBAAt(1400, 20)
	// Bottom status bar blank area (x=700, y=848) must be crisp HeaderBg (#FFFFFF = 255).
	statusPx := img.RGBAAt(700, 848)

	if sidebarPx.R != 245 || sidebarPx.G != 245 || sidebarPx.B != 245 {
		t.Fatalf("sidebar body = %v, want neutral SidebarBg (245,245,245,255)", sidebarPx)
	}
	if centerPx.R < 253 || centerPx.G < 253 || centerPx.B < 253 {
		t.Fatalf("center chat canvas = %v, want near-pure white (>=253), not InsetFrameBg gray", centerPx)
	}
	if int(centerPx.G) <= int(sidebarPx.G)+5 {
		t.Fatalf("expected center chat canvas (%v) to be clearly brighter than sidebar (%v) under Windows integrated chrome",
			centerPx, sidebarPx)
	}
	if rightPx.G <= sidebarPx.G || rightPx.G >= centerPx.G {
		t.Fatalf("expected right inspector (%v) to sit between sidebar (%v) and center canvas (%v)",
			rightPx, sidebarPx, centerPx)
	}
	if statusPx.R < 254 || statusPx.G < 254 || statusPx.B < 254 {
		t.Fatalf("bottom status bar = %v, want crisp HeaderBg white (>=254)", statusPx)
	}
}
