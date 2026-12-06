package gui

import (
	"github.com/egoist/mygo"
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

// shellOuterInsets returns the outer padding around skein-shell-stage.
// When integrated OS window chrome is active in inset-cards mode, the top
// outer gap is suppressed so top pane headers run flush to Y = 0 under
// macOS traffic lights, Windows caption buttons, and Linux GTK controls.
func (app *App) shellOuterInsets(tb titleBarClearance) edgeInsets {
	if !app.insetCards || app.settingsOpen {
		return edgeInsets{}
	}
	if tb.Integrated {
		return edgeInsets{Top: 0, Right: Space1, Bottom: Space1, Left: Space1}
	}
	v, h := EvenInset(Space1)
	return edgeInsets{Top: v, Right: h, Bottom: v, Left: h}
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
