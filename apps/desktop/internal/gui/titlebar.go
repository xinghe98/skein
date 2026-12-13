package gui

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// integratedTitleBarH matches the 44px top header band shared by the
// sidebar header, workspace chat header, and right review panel header
// so native OS window controls (macOS traffic lights, Windows caption
// buttons, Linux GTK controls) integrate cleanly without a separate OS bar.
const integratedTitleBarH = float32(44)

type titleBarClearance struct {
	Height     float32
	Left       float32
	Right      float32
	Bottom     float32
	Integrated bool
}

type edgeInsets struct {
	Top    float32
	Right  float32
	Bottom float32
	Left   float32
}

func computeTitleBarClearance(bar ui.TitleBar) titleBarClearance {
	integrated := bar.Height > 0 || bar.Left > 0 || bar.Right > 0 || bar.Bottom > 0
	h := integratedTitleBarH
	if bar.Height > h {
		h = bar.Height
	}
	return titleBarClearance{
		Height:     h,
		Left:       max(float32(0), bar.Left),
		Right:      max(float32(0), bar.Right),
		Bottom:     max(float32(0), bar.Bottom),
		Integrated: integrated,
	}
}

// titleBarEdgePad returns the horizontal padding needed inside a top-edge
// pane header so interactive controls clear OS window buttons occupying
// buttonSpan DIPs from the outer window edge, accounting for any outer
// shell horizontal inset already applied by inset-card framing.
func titleBarEdgePad(basePad, buttonSpan, outerInset float32) float32 {
	if buttonSpan <= 0 {
		return basePad
	}
	needed := buttonSpan - outerInset + Space2
	if needed > basePad {
		return needed
	}
	return basePad
}

// isWindowsIntegratedChrome reports whether the current window uses Windows'
// hidden-titlebar layout (right-anchored native Min/Max/Close buttons with no
// left-side traffic lights).
func isWindowsIntegratedChrome(tb titleBarClearance) bool {
	return tb.Integrated && tb.Right > 0 && tb.Left == 0
}

// usesInsetCardChrome reports whether workspace panes render as inset rounded
// cards. On Windows with integrated TitleBarHidden chrome, panes sit flush to
// the native Windows 11 DWM border and caption buttons to avoid double outer
// borders, clipped top-right Close-button corners, and non-concentric radii.
func (app *App) usesInsetCardChrome(tb titleBarClearance) bool {
	return app.insetCards && !isWindowsIntegratedChrome(tb)
}

func (app *App) effectiveSidebarRowStateBg(spec ThemeSpec) (hover, selected style.Color) {
	app.uiCtxMu.Lock()
	c := app.uiCtx
	app.uiCtxMu.Unlock()
	inset := app.insetCards
	if c != nil {
		inset = app.usesInsetCardChrome(computeTitleBarClearance(c.TitleBar().Get()))
	}
	return sidebarRowStateBg(spec, inset)
}

func (app *App) effectiveSidebarRowPressedBg(spec ThemeSpec) style.Color {
	app.uiCtxMu.Lock()
	c := app.uiCtx
	app.uiCtxMu.Unlock()
	inset := app.insetCards
	if c != nil {
		inset = app.usesInsetCardChrome(computeTitleBarClearance(c.TitleBar().Get()))
	}
	return sidebarRowPressedBg(spec, inset)
}

// shellOuterInsets returns the outer padding around skein-shell-stage.
// On Windows with integrated chrome, all four edges sit flush with the native
// DWM window frame. On macOS/Linux left-control integrated chrome, the top
// outer gap is suppressed so pane headers sit flush under traffic lights.
func (app *App) shellOuterInsets(tb titleBarClearance) edgeInsets {
	if !app.usesInsetCardChrome(tb) || app.settingsOpen {
		return edgeInsets{}
	}
	if tb.Integrated {
		return edgeInsets{Top: 0, Right: Space1, Bottom: Space1, Left: Space1}
	}
	v, h := EvenInset(Space1)
	return edgeInsets{Top: v, Right: h, Bottom: v, Left: h}
}

// paneFocusBorderColor returns a restrained, neutral border color for a
// workspace pane: quiet HairlineBorder at rest, subtly strengthened toward
// primary ink when focused (keeping calm monochrome chrome without
// harsh tinted full-height pane outlines).
func paneFocusBorderColor(spec ThemeSpec, focused bool) style.Color {
	base := spec.Tokens.HairlineBorder
	if !focused {
		return base
	}
	ink := spec.Tokens.ActiveBorder
	if spec.UI != nil {
		if base.Themed() {
			base = spec.UI.Resolve(base)
		}
		if spec.UI.Text.A > 0 {
			ink = spec.UI.Text
		}
		if ink.Themed() {
			ink = spec.UI.Resolve(ink)
		}
	}
	t := float32(0.14)
	if spec.Dark {
		t = 0.22
	}
	return base.MixOklab(ink, t)
}

// paneFocusHeaderBorder returns the bottom border width and color for a pane's
// 44px top header bar. In flat / Windows-flush chrome, a subtle 1.5px neutral
// hairline under the focused pane's header gives a calm, crisp focus cue with
// zero glare.
func paneFocusHeaderBorder(spec ThemeSpec, focused bool) (float32, style.Color) {
	base := spec.Tokens.HairlineBorder
	if !focused {
		return 1, base
	}
	ink := spec.Tokens.ActiveBorder
	if spec.UI != nil {
		if base.Themed() {
			base = spec.UI.Resolve(base)
		}
		if spec.UI.Text.A > 0 {
			ink = spec.UI.Text
		}
		if ink.Themed() {
			ink = spec.UI.Resolve(ink)
		}
	}
	return 1.5, base.MixOklab(ink, 0.26)
}

// insetPaneCardAttr returns the border and corner geometry for an inset
// workspace pane card. Width stays constant at 1 DIP across resting/focused
// states (preventing 1px interior layout jitter), and top corners flatten to 0
// with no redundant top stroke when touching Y = 0 under integrated titlebars.
func insetPaneCardAttr(spec ThemeSpec, tb titleBarClearance, bg style.Color, focused bool) style.Attr {
	borderCol := paneFocusBorderColor(spec, focused)
	if tb.Integrated {
		return style.Of(
			style.Background(bg),
			style.Radius(0, 0, RadiusCard, RadiusCard),
			style.Overflow(style.Clip),
			style.BorderWidth(0, 1, 1, 1),
			style.BorderColor(borderCol),
		)
	}
	return style.Of(
		style.Background(bg),
		style.Radius(RadiusCard),
		style.Overflow(style.Clip),
		style.BorderWidth(1),
		style.BorderColor(borderCol),
	)
}

// windowsWindowBorderColor derives a subtle, theme-harmonized 1px native
// Windows 11 DWM outer window border color for focused vs unfocused states.
func windowsWindowBorderColor(spec ThemeSpec, focused bool) style.Color {
	hairline := spec.Tokens.HairlineBorder
	text := style.Color{}
	if spec.UI != nil {
		text = spec.UI.Text
	}
	insetBg := spec.Tokens.InsetFrameBg
	if spec.UI != nil {
		if hairline.Themed() {
			hairline = spec.UI.Resolve(hairline)
		}
		if text.Themed() {
			text = spec.UI.Resolve(text)
		}
		if insetBg.Themed() {
			insetBg = spec.UI.Resolve(insetBg)
		}
	}
	if focused {
		t := float32(0.14)
		if spec.Dark {
			t = 0.18
		}
		return hairline.MixOklab(text, t).SRGB()
	}
	return hairline.MixOklab(insetBg, 0.35).SRGB()
}

// colorToWin32COLORREF encodes an sRGB color into Win32 0x00BBGGRR COLORREF
// format expected by DwmSetWindowAttribute(DWMWA_BORDER_COLOR).
func colorToWin32COLORREF(col style.Color) uint32 {
	srgb := col.SRGB()
	return uint32(srgb.R) | uint32(srgb.G)<<8 | uint32(srgb.B)<<16
}

// syncWindowButtonsTheme keeps native OS caption buttons (e.g. Windows
// minimize/maximize/close icons over a hidden titlebar) aligned with the
// active light/dark theme polarity.
func syncWindowButtonsTheme(win *mygo.Window, dark bool) {
	if win == nil {
		return
	}
	src := mygo.ThemeLight
	if dark {
		src = mygo.ThemeDark
	}
	win.SetWindowButtonsTheme(src)
}
