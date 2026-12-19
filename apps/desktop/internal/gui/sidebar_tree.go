package gui

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/internal/client"
)

const (
	sidebarTreeConnectorW float32 = 22
	sidebarTreeStemX      float32 = 14.0
	sidebarTreeElbowY     float32 = 15.0
	sidebarTreeCurveR     float32 = 4.5

	sidebarSubTreeIndentW        float32 = 18
	sidebarSubTreeStemX          float32 = 9.0
	sidebarSubTreeElbowY         float32 = 11.0
	sidebarParentStubStartY2Line float32 = 25.0
	sidebarParentStubStartY3Line float32 = 43.0
)

type sidebarTreeLineSpec struct {
	enabled bool
	metaFn  func() client.SidebarTreeRowMeta
}

func threadTreeNodesOf(threads []*threadItem) []client.SidebarTreeNode {
	if len(threads) == 0 {
		return nil
	}
	nodes := make([]client.SidebarTreeNode, len(threads))
	for i, th := range threads {
		if th == nil {
			continue
		}
		nodes[i] = client.SidebarTreeNode{
			ID:              th.ID,
			ParentSessionID: th.ParentSessionID,
		}
	}
	return nodes
}

// orderThreadsWithChildren arranges an already-sorted slice of sidebar threads
// into deterministic DFS pre-order so any child whose parent is in the same
// group appears directly beneath its parent while preserving sibling order.
func orderThreadsWithChildren(threads []*threadItem) []*threadItem {
	if len(threads) <= 1 {
		return threads
	}
	order := client.OrderSidebarTreeIndices(threadTreeNodesOf(threads))
	out := make([]*threadItem, len(order))
	for i, srcIdx := range order {
		out[i] = threads[srcIdx]
	}
	return out
}

// buildThreadTreeMeta computes per-thread nesting depth and connector topology
// for an ordered sidebar group/bucket via Layer 1 client.BuildSidebarTreeRows.
func buildThreadTreeMeta(threads []*threadItem) map[string]client.SidebarTreeRowMeta {
	if len(threads) == 0 {
		return nil
	}
	rows := client.BuildSidebarTreeRows(threadTreeNodesOf(threads))
	meta := make(map[string]client.SidebarTreeRowMeta, len(rows))
	for i, th := range threads {
		if th == nil || th.ID == "" {
			continue
		}
		if _, exists := meta[th.ID]; !exists {
			meta[th.ID] = rows[i]
		}
	}
	return meta
}

func drawSidebarTreeBranch(p *ui.Painter, stemX, topY, bottomY, elbowY, endX float32, lineCol s.Color, isLast bool) {
	col := resolvePainterColor(p, lineCol)
	if col.A == 0 || bottomY <= topY {
		return
	}
	maxY := bottomY - 1
	if elbowY > maxY {
		elbowY = topY + (bottomY-topY)*0.5
	}
	curveR := sidebarTreeCurveR
	if avail := elbowY - topY; avail < curveR {
		curveR = max(float32(0), avail)
	}
	if endX < stemX+curveR {
		endX = stemX + curveR
	}

	if !isLast {
		var stem ui.Path
		stem.MoveTo(stemX, topY).LineTo(stemX, bottomY)
		p.StrokePath(&stem, 1.0, col)

		var elbow ui.Path
		elbow.MoveTo(stemX, elbowY-curveR).
			QuadTo(stemX, elbowY, stemX+curveR, elbowY).
			LineTo(endX, elbowY)
		p.StrokePath(&elbow, 1.0, col)
		return
	}

	var branch ui.Path
	branch.MoveTo(stemX, topY).
		LineTo(stemX, elbowY-curveR).
		QuadTo(stemX, elbowY, stemX+curveR, elbowY).
		LineTo(endX, elbowY)
	p.StrokePath(&branch, 1.0, col)
}

// drawSidebarTreeConnector paints a crisp 1px curved tree branch line connecting
// a project/group header badge above to a root session row.
func drawSidebarTreeConnector(p *ui.Painter, r ui.Rect, lineCol s.Color, isLastChild bool) {
	if r.W <= 0 || r.H <= 0 {
		return
	}
	drawSidebarTreeBranch(p, r.X+sidebarTreeStemX, r.Y, r.Y+r.H, r.Y+sidebarTreeElbowY, r.X+r.W-2, lineCol, isLastChild)
}

// drawSidebarNestedTreeConnector paints a two-level connector for a nested
// sub-agent row. When hasOuterRail is true, it optionally continues the outer
// group vertical rail straight down and paints the inner sub-agent branch at
// sidebarTreeConnectorW + sidebarSubTreeStemX; in flat lists (hasOuterRail == false)
// it paints only the inner sub-agent branch at sidebarSubTreeStemX.
func drawSidebarNestedTreeConnector(
	p *ui.Painter,
	r ui.Rect,
	outerCol, innerCol s.Color,
	hasOuterRail, outerStemContinues, isLastBranch bool,
) {
	if r.W <= 0 || r.H <= 0 {
		return
	}
	innerStemX := r.X + sidebarSubTreeStemX
	if hasOuterRail {
		if outerStemContinues {
			resolvedOuter := resolvePainterColor(p, outerCol)
			if resolvedOuter.A != 0 {
				outerX := r.X + sidebarTreeStemX
				var stem ui.Path
				stem.MoveTo(outerX, r.Y).LineTo(outerX, r.Y+r.H)
				p.StrokePath(&stem, 1.0, resolvedOuter)
			}
		}
		innerStemX = r.X + sidebarTreeConnectorW + sidebarSubTreeStemX
	}
	drawSidebarTreeBranch(p, innerStemX, r.Y, r.Y+r.H, r.Y+sidebarSubTreeElbowY, r.X+r.W-2, innerCol, isLastBranch)
}

// drawSidebarParentDownStub paints a subtle 1px vertical stub extending from
// below a parent row's harness icon column down to the row's bottom edge so its
// nested child branch visibly grows out of the parent row at the exact same X.
func drawSidebarParentDownStub(p *ui.Painter, r ui.Rect, innerCol s.Color, startOffsetY float32) {
	if r.W <= sidebarSubTreeStemX+1 || r.H <= 4 {
		return
	}
	col := resolvePainterColor(p, innerCol)
	if col.A == 0 {
		return
	}
	startY := r.Y + startOffsetY
	maxStart := r.Y + r.H - 4
	if startY > maxStart {
		startY = maxStart
	}
	if startY < r.Y {
		startY = r.Y
	}
	stemX := r.X + sidebarSubTreeStemX
	var stub ui.Path
	stub.MoveTo(stemX, startY).LineTo(stemX, r.Y+r.H)
	p.StrokePath(&stub, 1.0, col)
}

// drawSidebarDoneCheckCircle paints a 15x15 circular outline checkmark for idle/done
// unread session rows, stroked in the theme's semantic StatusDone token.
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

// drawSidebarApprovalQuestionCircle paints a 15x15 circular outline question mark
// (`○?`) matching drawSidebarDoneCheckCircle's geometry and stroke weight for sessions
// awaiting approval or user input, stroked in StatusApproval or StatusPlan.
func drawSidebarApprovalQuestionCircle(p *ui.Painter, r ui.Rect, col s.Color) {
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

	var hook ui.Path
	hook.MoveTo(cx-rad*0.26, cy-rad*0.24).
		CubeTo(cx-rad*0.22, cy-rad*0.54, cx+rad*0.28, cy-rad*0.52, cx+rad*0.26, cy-rad*0.20).
		CubeTo(cx+rad*0.25, cy-rad*0.02, cx, cy-rad*0.02, cx, cy+rad*0.10).
		LineTo(cx, cy+rad*0.18)
	p.StrokePath(&hook, 1.3, resolved)

	dotR := max(float32(0.85), rad*0.135)
	p.FillPath(colleagueCirclePath(cx, cy+rad*0.44, dotR), resolved)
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
