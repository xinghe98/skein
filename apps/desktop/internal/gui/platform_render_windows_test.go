//go:build windows

package gui

import (
	"image/color"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestWindowsPlatformRenderThemePreservesCanonicalAndDisablesClearType(t *testing.T) {
	builtins := BuiltinThemes()
	if len(builtins) == 0 {
		t.Fatal("BuiltinThemes() returned empty slice")
	}

	wantFont := "MiSans, Segoe UI Variable Text, Microsoft YaHei UI, Segoe UI"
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
