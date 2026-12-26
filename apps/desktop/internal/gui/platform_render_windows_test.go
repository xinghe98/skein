//go:build windows

package gui

import (
	"image/color"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestWindowsPlatformRenderThemePreservesCanonicalAndDisablesClearType(t *testing.T) {
	builtins := BuiltinThemes()
	if len(builtins) == 0 {
		t.Fatal("BuiltinThemes() returned empty slice")
	}

	wantFont := "Geist, Segoe UI Variable Text, Noto Sans SC, Noto Sans CJK SC, Microsoft YaHei UI, Segoe UI"
	if got := platformDefaultUIFont(); got != wantFont {
		t.Fatalf("platformDefaultUIFont() = %q, want %q", got, wantFont)
	}
	wantChatFont := "Geist, Segoe UI Variable Text, Noto Sans SC, Noto Sans CJK SC, Microsoft YaHei UI, Segoe UI"
	if got := platformChatFont(); got != wantChatFont {
		t.Fatalf("platformChatFont() = %q, want %q", got, wantChatFont)
	}
	wantCodeFont := "Cascadia Mono, Cascadia Code, Geist, Noto Sans SC, Noto Sans CJK SC, Consolas, monospace"
	if got := platformCodeFont(); got != wantCodeFont {
		t.Fatalf("platformCodeFont() = %q, want %q", got, wantCodeFont)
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

			// 2. Inspect neutral-text sidebar nav actions + search band (y=46..120:
			// "+ 新建对话", "搜索", and "打开项目" directly below the 44px header —
			// strictly neutral monochrome ink over neutral surface, avoiding the 6px
			// semantic host status dot in the 44px header and colored badges below).
			// Under ClearType 3x1 RGB, vertical stems split into cyan (#54A4D9, B-R=133)
			// and orange (#9F5822, R-B=125). Under grayscale AA, every pixel stays near
			// neutral slate (|R-B| <= 30) while still rendering real high-contrast glyphs.
			maxRBDelta := 0
			brightInkPixels := 0
			var worstPx color.RGBA
			worstX, worstY := 0, 0
			bgRef := img.RGBAAt(12, 48)
			for y := 46; y < 120 && y < b.Max.Y; y++ {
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
// renders both bundled Geist Latin glyphs and CJK fallback glyphs with uniform,
// clean weight progression across Regular (400), Medium (500), and Semibold (600)
// in both chrome (platformDefaultUIFont) and chat prose (platformChatFont).
func TestWindowsGeistAndCJKFallbackWeightUniformity(t *testing.T) {
	if err := EnsureBuiltinFontsRegistered(); err != nil {
		t.Fatalf("EnsureBuiltinFontsRegistered() failed: %v", err)
	}

	hasFamily := func(name string) bool {
		for _, ff := range ui.FontFamilies() {
			if strings.EqualFold(ff.Name, name) {
				return true
			}
		}
		return false
	}
	hasNotoCJK := hasFamily("Noto Sans SC") || hasFamily("Noto Sans CJK SC")
	hasSegoeVar := hasFamily("Segoe UI Variable Text")

	measureInk := func(fontStack, glyph string, weight style.Weight) int {
		bg := style.RGB(255, 255, 255)
		fg := style.RGB(0, 0, 0)
		tt := ui.NewTesterWith(func() {
			c := ui.Current()
			th := *ui.LightTheme()
			th.Background = bg.Alpha(windowsGrayscaleSurfaceAlpha)
			th.Surface = bg.Alpha(windowsGrayscaleSurfaceAlpha)
			th.Text = fg
			th.Font = fontStack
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

	uiFont := platformDefaultUIFont()
	for _, ch := range []string{"A", "g", "8"} {
		regInk := measureInk(uiFont, ch, 400)
		medInk := measureInk(uiFont, ch, style.Medium)
		semiInk := measureInk(uiFont, ch, style.Semibold)
		if regInk < 800 {
			t.Fatalf("Latin Geist glyph %q Regular(400) ink = %d, expected rendered glyph", ch, regInk)
		}
		if medRatio := float64(medInk) / float64(regInk); medRatio < 1.10 {
			t.Errorf("Latin Geist glyph %q Medium(500) ink ratio = %.2f (regular=%d medium=%d), want >= 1.10",
				ch, medRatio, regInk, medInk)
		}
		if ratio := float64(semiInk) / float64(regInk); ratio < 1.20 {
			t.Errorf("Latin Geist glyph %q Semibold(600) ink ratio = %.2f (regular=%d semibold=%d), want >= 1.20",
				ch, ratio, regInk, semiInk)
		}
	}
	for _, ch := range []string{"无", "行", "放", "新", "差", "环", "联", "会", "话", "预"} {
		regInk := measureInk(uiFont, ch, 400)
		medInk := measureInk(uiFont, ch, style.Medium)
		semiInk := measureInk(uiFont, ch, style.Semibold)
		if regInk < 800 {
			t.Fatalf("CJK fallback glyph %q Regular(400) ink = %d, expected rendered glyph", ch, regInk)
		}
		if hasNotoCJK {
			if medRatio := float64(medInk) / float64(regInk); medRatio < 1.10 {
				t.Errorf("CJK fallback glyph %q Medium(500) ink ratio = %.2f (regular=%d medium=%d), want >= 1.10 when Noto Sans SC is installed",
					ch, medRatio, regInk, medInk)
			}
		}
		if ratio := float64(semiInk) / float64(regInk); ratio < 1.10 {
			t.Errorf("CJK fallback glyph %q Semibold(600) ink ratio = %.2f (regular=%d semibold=%d), want >= 1.10",
				ch, ratio, regInk, semiInk)
		}
	}

	if hasSegoeVar && hasNotoCJK {
		chatFont := platformChatFont()
		for _, ch := range []string{"S", "新", "会"} {
			regInk := measureInk(chatFont, ch, 400)
			medInk := measureInk(chatFont, ch, style.Medium)
			semiInk := measureInk(chatFont, ch, style.Semibold)
			if medRatio := float64(medInk) / float64(regInk); medRatio < 1.08 {
				t.Errorf("chat font glyph %q Medium(500) ink ratio = %.2f (regular=%d medium=%d), want >= 1.08",
					ch, medRatio, regInk, medInk)
			}
			if semiRatio := float64(semiInk) / float64(medInk); semiRatio < 1.08 {
				t.Errorf("chat font glyph %q Semibold(600)/Medium(500) ink ratio = %.2f (medium=%d semibold=%d), want >= 1.08",
					ch, semiRatio, medInk, semiInk)
			}
		}
	}
}

// TestWindowsFlatChromeUsesPureCanvasBackgroundNotInsetFrame guards against the
// regression where skein-root painted InsetFrameBg (#EFEFEF) behind a transparent
// center workspace under Windows integrated titlebars (producing a dingy gray
// center chat canvas darker than the sidebar), and verifies the Zeron canvas
// rule's light surface allocation, read straight from the theme tokens:
// Sidebar (SidebarBg, #F7F8FA) < Center Chat Canvas = Right Inspector
// (UI.Background, pure #FFFFFF; the inspector is a content pane) & Status Bar.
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

	spec := BuiltinThemes()[5]
	wantSidebar := spec.SidebarBg.SRGB()
	wantCanvas := spec.UI.Background.SRGB()
	if wantCanvas.R != 255 || wantCanvas.G != 255 || wantCanvas.B != 255 {
		t.Fatalf("Dusk Light UI.Background = %v, want pure #FFFFFF canvas (Zeron canvas rule)", wantCanvas)
	}
	near := func(got, want uint8) bool {
		d := int(got) - int(want)
		return d >= -1 && d <= 1
	}

	// Sidebar body (x=40, y=500) must be the SidebarBg token (#F7F8FA).
	sidebarPx := img.RGBAAt(40, 500)
	// Center chat canvas margin (x=700, y=500) must be pure UI.Background (#FFFFFF).
	centerPx := img.RGBAAt(700, 500)
	// Right inspector panel header blank area (x=1400, y=20) is a content pane:
	// it shares the pure white canvas.
	rightPx := img.RGBAAt(1400, 20)
	// Bottom status bar blank area (x=700, y=848) must be crisp HeaderBg (#FFFFFF = 255).
	statusPx := img.RGBAAt(700, 848)

	if !near(sidebarPx.R, wantSidebar.R) || !near(sidebarPx.G, wantSidebar.G) || !near(sidebarPx.B, wantSidebar.B) {
		t.Fatalf("sidebar body = %v, want SidebarBg token (%d,%d,%d)", sidebarPx, wantSidebar.R, wantSidebar.G, wantSidebar.B)
	}
	if centerPx.R < 254 || centerPx.G < 254 || centerPx.B < 254 {
		t.Fatalf("center chat canvas = %v, want pure white canvas (>=254), not InsetFrameBg gray", centerPx)
	}
	if int(centerPx.G) <= int(sidebarPx.G)+5 {
		t.Fatalf("expected center chat canvas (%v) to be clearly brighter than sidebar (%v) under Windows integrated chrome",
			centerPx, sidebarPx)
	}
	if rightPx.R < 254 || rightPx.G < 254 || rightPx.B < 254 {
		t.Fatalf("right inspector = %v, want the pure white content canvas (>=254) like the center (%v), not a sidebar-grey mix",
			rightPx, centerPx)
	}
	if statusPx.R < 254 || statusPx.G < 254 || statusPx.B < 254 {
		t.Fatalf("bottom status bar = %v, want crisp HeaderBg white (>=254)", statusPx)
	}
}

// TestWindowsRenderedMarkdownHasOpaqueBackbufferAndZeroClearTypeFringing renders
// a rich assistant Markdown response (headings, bold prose, inline code, fenced
// Go code with Chinese comments, blockquote, GitHub alert, and Editorial Ledger
// GFM table) at 1.0x DPI in both Skein Dark and Dusk Light to verify 100% opaque
// backbuffer pixels and zero ClearType RGB chromatic fringing on neutral prose
// and table cells.
func TestWindowsRenderedMarkdownHasOpaqueBackbufferAndZeroClearTypeFringing(t *testing.T) {
	richMD := strings.Join([]string{
		"# 架构评审与排版验证 Architecture Review",
		"",
		"正文使用 **Geist 与二维抗锯齿中文字体** 对齐整数像素网格。",
		"",
		"| 模块 | 耗时 | 状态 |",
		"| :--- | :---: | ---: |",
		"| 路由引擎 | 12ms | 正常 |",
		"| 排版渲染 | 18ms | 就绪 |",
		"",
		"## 代码与引用 Code & Editorial Notes",
		"",
		"调用 `HandleRequest` 处理并校验输入路径。",
		"",
		"```go title=\"router.go\"",
		"// 校验请求路径并返回结果",
		"func HandleRequest(path string) bool {",
		"    return path != \"\"",
		"}",
		"```",
		"",
		"> 编辑批注：保持代码块与引用块的视觉层级克制清晰。",
		"",
		"> [!TIP]",
		"> 所有正文字号与行高均严格落在整数 DIP 像素网格上。",
	}, "\n")

	for _, tc := range []struct {
		name     string
		themeIdx int
		dark     bool
	}{
		{name: "SkeinDark", themeIdx: 0, dark: true},
		{name: "DuskLight", themeIdx: 5, dark: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := New(Options{Headless: true, InitialLocale: "zh-CN"})
			defer app.Close()
			app.themeIdx = tc.themeIdx
			app.rightPanelOpen = false
			app.planSteps = nil
			app.syncMarkdownThemes()

			th := app.activeThread()
			th.PendingApproval = nil
			th.Messages = []*timelineMessage{
				{
					ID:      1201,
					MsgKey:  "win-md-rich",
					Role:    protocol.RoleAssistant,
					Harness: protocol.HarnessOMP,
					Done:    true,
					Content: richMD,
				},
			}
			app.notifyAll()

			tt := ui.NewTesterWith(app.View, 1280, 960, ui.TesterOptions{Dark: tc.dark})
			tt.SetScale(1)
			tt.Advance(2 * time.Second)
			tt.Frame()

			joined := strings.Join(tt.Texts(), "\n")
			for _, want := range []string{
				"Architecture Review",
				"路由引擎",
				"HandleRequest",
				"校验请求路径并返回结果",
				"编辑批注",
				"Tip",
			} {
				if !strings.Contains(joined, want) {
					t.Fatalf("%s: rendered markdown missing %q", tc.name, want)
				}
			}

			img := tt.Image()
			b := img.Bounds()

			// 1. Every rendered backbuffer pixel must remain 100% opaque (A=255).
			for y := b.Min.Y; y < b.Max.Y; y += 5 {
				for x := b.Min.X; x < b.Max.X; x += 5 {
					if px := img.RGBAAt(x, y); px.A != 255 {
						t.Fatalf("%s: pixel (%d,%d) alpha = %d, want 255 (opaque backbuffer)", tc.name, x, y, px.A)
					}
				}
			}

			// 2. Inspect neutral Markdown heading + bold prose + Editorial Ledger
			// table region in the center chat pane (strictly neutral ink + hairline
			// rules, well above the colored inline code / syntax / alert blocks).
			// Under ClearType 3x1 RGB, stems split into cyan/orange (|R-B| > 100);
			// under grayscale AA, every neutral glyph pixel keeps |R-B| <= 35.
			bgRef := img.RGBAAt(b.Max.X-24, 120)
			maxRBDelta := 0
			brightInkPixels := 0
			var worstPx color.RGBA
			worstX, worstY := 0, 0
			for y := 95; y < 275 && y < b.Max.Y; y++ {
				for x := 340; x < 1100 && x < b.Max.X; x++ {
					px := img.RGBAAt(x, y)
					delta := absInt(int(px.R) - int(px.B))
					if delta > maxRBDelta {
						maxRBDelta = delta
						worstPx = px
						worstX, worstY = x, y
					}
					if absInt(int(px.G)-int(bgRef.G)) > 55 {
						brightInkPixels++
					}
				}
			}
			if brightInkPixels < 80 {
				t.Fatalf("%s: expected rendered neutral Markdown heading/prose/table ink pixels, got only %d", tc.name, brightInkPixels)
			}
			if maxRBDelta > 35 {
				t.Fatalf("%s: detected ClearType RGB chromatic fringing in neutral Markdown prose/table at (%d,%d): RGBA=%v (|R-B|=%d > 35)",
					tc.name, worstX, worstY, worstPx, maxRBDelta)
			}
		})
	}
}
