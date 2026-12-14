package gui

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	sidebarTreeConnectorW float32 = 22
	sidebarTreeStemX      float32 = 14.0
	sidebarTreeElbowY     float32 = 15.0
	sidebarTreeCurveR     float32 = 4.5
)

type sidebarTreeLineSpec struct {
	enabled     bool
	isLastChild func() bool
}

// drawSidebarTreeConnector paints a crisp 1px curved tree branch line connecting
// a project/group header badge above to a child session row.
func drawSidebarTreeConnector(p *ui.Painter, r ui.Rect, lineCol s.Color, isLastChild bool) {
	if r.W <= 0 || r.H <= 0 {
		return
	}
	col := resolvePainterColor(p, lineCol)
	if col.A == 0 {
		return
	}
	stemX := r.X + sidebarTreeStemX
	elbowY := r.Y + sidebarTreeElbowY
	maxY := r.Y + r.H - 1
	if elbowY > maxY {
		elbowY = r.Y + r.H*0.5
	}
	curveR := sidebarTreeCurveR
	if avail := elbowY - r.Y; avail < curveR {
		curveR = max(float32(0), avail)
	}
	endX := r.X + r.W - 2
	if endX < stemX+curveR {
		endX = stemX + curveR
	}

	if !isLastChild {
		var stem ui.Path
		stem.MoveTo(stemX, r.Y).LineTo(stemX, r.Y+r.H)
		p.StrokePath(&stem, 1.0, col)

		var elbow ui.Path
		elbow.MoveTo(stemX, elbowY-curveR).
			QuadTo(stemX, elbowY, stemX+curveR, elbowY).
			LineTo(endX, elbowY)
		p.StrokePath(&elbow, 1.0, col)
		return
	}

	var branch ui.Path
	branch.MoveTo(stemX, r.Y).
		LineTo(stemX, elbowY-curveR).
		QuadTo(stemX, elbowY, stemX+curveR, elbowY).
		LineTo(endX, elbowY)
	p.StrokePath(&branch, 1.0, col)
}

// drawSidebarDoneCheckCircle paints a 15x15 circular outline checkmark for idle/done
// unselected session rows, stroked in the theme's semantic StatusDone token.
func drawSidebarDoneCheckCircle(p *ui.Painter, r ui.Rect, col s.Color) {
	if r.W < 6 || r.H < 6 {
		return
	}
	resolved := resolvePainterColor(p, col)
	if resolved.A == 0 {
		return
	}
	cx := r.X + r.W*0.5
	cy := r.Y + r.H*0.5
	rad := min(r.W, r.H)*0.5 - 1.25
	if rad < 2 {
		rad = 2
	}
	p.StrokePath(colleagueCirclePath(cx, cy, rad), 1.25, resolved)

	var chk ui.Path
	chk.MoveTo(cx-rad*0.42, cy+rad*0.02).
		LineTo(cx-rad*0.10, cy+rad*0.36).
		LineTo(cx+rad*0.46, cy-rad*0.28)
	p.StrokePath(&chk, 1.3, resolved)
}

// drawSidebarPlusIcon paints a crisp 15x15 '+' glyph for the New Thread nav row.
func drawSidebarPlusIcon(p *ui.Painter, r ui.Rect, col s.Color) {
	if r.W < 6 || r.H < 6 {
		return
	}
	resolved := resolvePainterColor(p, col)
	if resolved.A == 0 {
		return
	}
	cx := r.X + r.W*0.5
	cy := r.Y + r.H*0.5
	half := min(r.W, r.H) * 0.32
	var horiz ui.Path
	horiz.MoveTo(cx-half, cy).LineTo(cx+half, cy)
	p.StrokePath(&horiz, 1.5, resolved)

	var vert ui.Path
	vert.MoveTo(cx, cy-half).LineTo(cx, cy+half)
	p.StrokePath(&vert, 1.5, resolved)
}
