//go:build windows

package gui

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// windowsGrayscaleSurfaceAlpha is 254/255 (~99.61%).
//
// On Windows, MyGo's DirectWrite backend enables full-strength 3x1 RGB
// ClearType subpixel rendering with per-channel Direct2D gamma-1.8 coverage
// amplification whenever Painter.opaque is true (i.e. any enclosing box paints
// a style.Background with A == 255). At 100% DPI (96 DPI) on dark UI themes,
// OLED/VA/BGR monitors, or 4:2:0 remote streams, 3x1 RGB ClearType produces
// heavy cyan/orange and blue/magenta color fringing ("虚影") and per-glyph
// subpixel phase sharpness jitter.
//
// Painting the window's solid A=255 backdrop via Painter.Fill in skein-root's
// Draw hook (which does not register an opaqueBox in Painter.under) while
// keeping container surface fills at A=254 keeps the swap chain backbuffer
// 100% opaque with zero visible color shift (<=1 LSB) and routes all Windows
// text uniformly through DirectWrite's crisp 1x1 grayscale MaskAtlas (matching
// macOS CoreText and Windows 11 WinUI 3), with zero offscreen layers and 4x
// lower glyph atlas texture bandwidth.
const windowsGrayscaleSurfaceAlpha float32 = 254.0 / 255.0

// platformDefaultUIFont returns the Windows default UI font stack.
//
// Bundled Geist (variable font registered via EnsureBuiltinFontsRegistered,
// standard CSS wght 100..900) renders Latin, digits, and UI symbols cleanly.
// For CJK and extended glyphs, prefer Windows 11's 2D-antialiased variable
// faces ("Segoe UI Variable Text" and inbox "Noto Sans SC", plus user-installed
// "Noto Sans CJK SC") ahead of legacy "Microsoft YaHei UI" / "Segoe UI":
// legacy Microsoft YaHei UI only ships weights 290/400/700 (collapsing 500
// Medium down to 400 next to Geist 500) and requests DirectWrite NATURAL
// (1D horizontal-only AA with aggressive TrueType grid-fitting), causing
// jagged edges and uneven stroke weights at 100% DPI under grayscale AA.
func platformDefaultUIFont() string {
	return GeneratedMetrics().Typography.UIFontFamily + ", Segoe UI Variable Text, Noto Sans SC, Noto Sans CJK SC, Microsoft YaHei UI, Segoe UI"
}

// platformChatFont returns the Windows font stack for chat prose and Markdown,
// unifying Latin and digits on bundled 2D-antialiased Geist while routing CJK
// glyphs to Windows 11's 2D-antialiased variable faces ("Segoe UI Variable Text",
// "Noto Sans SC", "Noto Sans CJK SC"), keeping legacy 1D-aliased
// "Microsoft YaHei UI" and "Segoe UI" as last-resort fallbacks.
func platformChatFont() string {
	return GeneratedMetrics().Typography.UIFontFamily + ", Segoe UI Variable Text, Noto Sans SC, Noto Sans CJK SC, Microsoft YaHei UI, Segoe UI"
}

// platformCodeFont returns the Windows monospace font stack with explicit 2D
// CJK fallback so Chinese/Japanese/Korean comments and identifiers inside code
// blocks, inline code, and fence titles resolve to 2D-antialiased Noto Sans SC
// instead of falling through generic "monospace" to 1D Microsoft YaHei UI.
func platformCodeFont() string {
	return "Cascadia Mono, Cascadia Code, " + GeneratedMetrics().Typography.UIFontFamily + ", Noto Sans SC, Noto Sans CJK SC, Consolas, monospace"
}

func platformUseGrayscaleTextBackdrop() bool {
	return true
}

func windowsGrayscaleSurface(c style.Color) style.Color {
	if c.A == 255 {
		return c.Alpha(windowsGrayscaleSurfaceAlpha)
	}
	return c
}

// prepareRenderTheme adapts a canonical ThemeSpec for Windows rendering so
// every surface/background token keeps MyGo's Painter on DirectWrite grayscale
// antialiasing while preserving exact canonical colors on BuiltinThemes() for
// WCAG contrast checks and non-Windows platforms.
func prepareRenderTheme(spec ThemeSpec) ThemeSpec {
	out := spec
	if spec.UI != nil {
		u := *spec.UI
		if u.Font == "" {
			u.Font = platformDefaultUIFont()
		}
		u.Background = windowsGrayscaleSurface(u.Background)
		u.Surface = windowsGrayscaleSurface(u.Surface)
		u.SurfaceHover = windowsGrayscaleSurface(u.SurfaceHover)
		u.SurfacePressed = windowsGrayscaleSurface(u.SurfacePressed)
		u.Accent = windowsGrayscaleSurface(u.Accent)
		u.AccentHover = windowsGrayscaleSurface(u.AccentHover)
		u.AccentPressed = windowsGrayscaleSurface(u.AccentPressed)
		u.InactiveAccent = windowsGrayscaleSurface(u.InactiveAccent)
		u.Danger = windowsGrayscaleSurface(u.Danger)
		u.Warning = windowsGrayscaleSurface(u.Warning)
		u.Success = windowsGrayscaleSurface(u.Success)
		u.Inverse = windowsGrayscaleSurface(u.Inverse)
		out.UI = &u
	}

	out.SidebarBg = windowsGrayscaleSurface(out.SidebarBg)
	out.HeaderBg = windowsGrayscaleSurface(out.HeaderBg)
	out.ComposerBg = windowsGrayscaleSurface(out.ComposerBg)
	out.StatusNormal = windowsGrayscaleSurface(out.StatusNormal)
	out.StatusInsert = windowsGrayscaleSurface(out.StatusInsert)
	out.StatusTerm = windowsGrayscaleSurface(out.StatusTerm)
	out.StatusVisual = windowsGrayscaleSurface(out.StatusVisual)
	out.StatusCommand = windowsGrayscaleSurface(out.StatusCommand)
	out.StatusOverlay = windowsGrayscaleSurface(out.StatusOverlay)
	out.FlashLabelBg = windowsGrayscaleSurface(out.FlashLabelBg)

	tok := out.Tokens
	tok.InsetFrameBg = windowsGrayscaleSurface(tok.InsetFrameBg)
	tok.CardBg = windowsGrayscaleSurface(tok.CardBg)
	tok.TrayBg = windowsGrayscaleSurface(tok.TrayBg)
	tok.PopoverBg = windowsGrayscaleSurface(tok.PopoverBg)
	tok.SliderTrackBg = windowsGrayscaleSurface(tok.SliderTrackBg)
	tok.PrimaryBtnBg = windowsGrayscaleSurface(tok.PrimaryBtnBg)
	tok.PrimaryBtnHoverBg = windowsGrayscaleSurface(tok.PrimaryBtnHoverBg)
	tok.PrimaryBtnActiveBg = windowsGrayscaleSurface(tok.PrimaryBtnActiveBg)
	tok.SidebarHoverBg = windowsGrayscaleSurface(tok.SidebarHoverBg)
	tok.SidebarPressedBg = windowsGrayscaleSurface(tok.SidebarPressedBg)
	tok.SidebarSelectedBg = windowsGrayscaleSurface(tok.SidebarSelectedBg)
	tok.InsetSidebarHoverBg = windowsGrayscaleSurface(tok.InsetSidebarHoverBg)
	tok.InsetSidebarPressedBg = windowsGrayscaleSurface(tok.InsetSidebarPressedBg)
	tok.InsetSidebarSelectedBg = windowsGrayscaleSurface(tok.InsetSidebarSelectedBg)
	out.Tokens = tok

	return out
}

func prepareRenderThemeCatalog(list []ThemeSpec) []ThemeSpec {
	if len(list) == 0 {
		return nil
	}
	out := make([]ThemeSpec, len(list))
	for i, spec := range list {
		out[i] = prepareRenderTheme(spec)
	}
	return out
}

func configurePlatformRootSurface(c *ui.Context) {
	if c == nil {
		return
	}
	// Clear the implicit opaque style.Palette.Background on the engine root so
	// Painter.under does not start with a full-window opaqueBox (which would
	// re-enable 3x1 RGB ClearType). skein-root paints the exact A=255 solid
	// backdrop in its Draw hook so the window swap chain stays 100% opaque.
	c.Root().Style(style.Background(style.Transparent))
}
