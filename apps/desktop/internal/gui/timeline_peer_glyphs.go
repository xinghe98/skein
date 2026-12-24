// Package gui — Selvedge & Shuttle (布边与梭) custom vector glyphs, gutter
// thread painters, route bridge, quote running-stitch, file glyph, and Layer 1
// coupling helpers for peer collaboration timeline cards.
package gui

import (
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	peerGutterW              = assistantMetaSlot + SpaceTight // 20 DIPs: 14px Shuttle Column + 6px inset
	peerShuttleCX            = assistantMetaSlot / 2          // 7 DIPs: aligns with assistant mark centre
	peerHeaderH              = float32(24)                    // compact unified card header band height
	peerCardRadius           = float32(RadiusLG)              // crisp 8px dispatch-slip corner radius
	peerKnotD                = float32(4.5)
	peerRingD                = float32(5.5)
	peerRingStroke           = float32(1.15)
	peerWeftStroke           = float32(1.0)
	peerLaneOffset           = float32(4)
	peerStitchOn             = float32(2.5)
	peerStitchOff            = float32(3.0)
	peerRelayStitchPeriodSec = 1.4
)

// PeerRelayStitchColor derives the SC 1.4.11 (>= 3.0:1) running-stitch color
// for coupled peer-to-assistant threads from kindFg and spec.UI.TextMuted over
// spec.UI.Background, hardening via EnsureContrast for custom themes.
func PeerRelayStitchColor(spec ThemeSpec, kindFg style.Color) style.Color {
	var muted, bg style.Color
	if spec.UI != nil {
		muted = spec.UI.TextMuted
		bg = spec.UI.Background
	}
	base := kindFg
	if muted.IsSet() && muted.A > 0 {
		base = kindFg.MixOklab(muted, 0.35)
	}
	cand := base.Alpha(0.70)
	if !bg.IsSet() || bg.A == 0 {
		return cand
	}
	return EnsureContrast(cand, bg, 3.0)
}

type peerSelvedgeState struct {
	mark          client.PeerSelvedgeMark // arrive | depart | span_in | span_out | snag
	direction     client.PeerDirection    // incoming | outgoing | broadcast_in | broadcast_out
	isOutgoing    bool
	isBroadcast   bool
	headerCenterY float32     // real card header vertical centre (relative to gutter top)
	headerBottomY float32     // real card header bottom edge (relative to gutter top)
	knot          style.Color // solid incoming knot / outgoing halo colour
	ring          style.Color // outgoing hollow ring colour
	thread        style.Color // static directional gutter ink
	live          style.Color // dynamic coupled running-stitch colour
	snag          style.Color // snagCol
	expanded      bool        // body shown (expanded or Visual)
	coupled       bool        // ResolvePeerCoupling.Coupled
	relayLive     bool        // ResolvePeerCoupling.Live
	hopKnots      int         // client.PeerHopKnots(HopDepth): 0..2
	strokeW       float32     // GlyphStrokeWeight(dark)*0.9
	startedAt     time.Time   // coupled assistant turn start (for slow-FPS throttle)
}

func peerTimelineBackground(spec ThemeSpec) style.Color {
	if spec.UI != nil && spec.UI.Background.IsSet() && spec.UI.Background.A > 0 {
		return spec.UI.Background
	}
	return style.Palette.Background
}

func peerTimelineTextMuted(spec ThemeSpec) style.Color {
	if spec.UI != nil && spec.UI.TextMuted.IsSet() && spec.UI.TextMuted.A > 0 {
		return spec.UI.TextMuted
	}
	return style.Palette.TextMuted
}

func peerTimelineText(spec ThemeSpec) style.Color {
	if spec.UI != nil && spec.UI.Text.IsSet() && spec.UI.Text.A > 0 {
		return spec.UI.Text
	}
	return style.Palette.Text
}

func peerTimelineAccent(spec ThemeSpec) style.Color {
	if spec.UI != nil && spec.UI.Accent.IsSet() && spec.UI.Accent.A > 0 {
		return spec.UI.Accent
	}
	return style.Palette.Accent
}

func (app *App) peerDirectionColors(spec ThemeSpec) (incomingInk, outgoingInk, incomingBorder, outgoingBorder style.Color) {
	bg := peerTimelineBackground(spec)
	incomingInk = EnsureContrast(spec.Tokens.StatusWorking, bg, 3.0)
	outgoingInk = EnsureContrast(peerTimelineTextMuted(spec), bg, 3.0)
	incomingBorder = incomingInk
	outgoingBorder = EnsureContrast(peerTimelineTextMuted(spec), spec.Tokens.CardBg, 3.0)
	return incomingInk, outgoingInk, incomingBorder, outgoingBorder
}

// peerCouplingFor resolves Layer 1 coupling between the peer card at th.Messages[idx]
// and the immediately following timeline row at th.Messages[idx+1].
func peerCouplingFor(th *threadItem, idx int) client.PeerCoupling {
	if th == nil || idx < 0 || idx+1 >= len(th.Messages) {
		return client.PeerCoupling{}
	}
	cur := th.Messages[idx]
	next := th.Messages[idx+1]
	if cur == nil || cur.PeerCard == nil || next == nil {
		return client.PeerCoupling{}
	}
	return client.ResolvePeerCoupling(
		cur.PeerCard.MessageID,
		cur.PeerCard.WokeTurn,
		next.Role == protocol.RoleAssistant,
		next.PeerTrigger,
		next.Done,
	)
}

func resolveMessageIndex(th *threadItem, msg *timelineMessage, idx int) int {
	if th == nil || len(th.Messages) == 0 {
		return -1
	}
	if idx >= 0 && idx < len(th.Messages) && (msg == nil || th.Messages[idx] == msg) {
		return idx
	}
	if msg != nil {
		for i, cand := range th.Messages {
			if cand == msg {
				return i
			}
		}
	}
	return -1
}

// peerSelvedgeStateFor projects the Shuttle Column gutter painter state from
// the current theme, Layer 1 mark/coupling/hop rules, and disclosure state.
func (app *App) peerSelvedgeStateFor(
	th *threadItem,
	msg *timelineMessage,
	pc *timelinePeerCard,
	idx int,
	opened bool,
) peerSelvedgeState {
	spec := app.currentTheme()
	var (
		dir      client.PeerDirection
		kind     protocol.PeerMessageKind
		steered  bool
		hopDepth int
	)
	if pc != nil {
		dir = pc.Direction
		kind = pc.Kind
		steered = pc.SteeredTurn
		hopDepth = pc.HopDepth
	}
	_, kindFg, _, _ := app.peerKindBadge(spec, kind)
	gutterIn, gutterOut, _, _ := app.peerDirectionColors(spec)
	isOutgoing := peerCardIsOutgoing(dir)
	isBroadcast := client.IsPeerDirectionBroadcast(dir)

	resolvedIdx := resolveMessageIndex(th, msg, idx)
	coupling := peerCouplingFor(th, resolvedIdx)

	var startedAt time.Time
	if coupling.Live && th != nil && resolvedIdx >= 0 && resolvedIdx+1 < len(th.Messages) && th.Messages[resolvedIdx+1] != nil {
		startedAt = th.Messages[resolvedIdx+1].ThoughtStartedAt
	}
	if startedAt.IsZero() && pc != nil {
		startedAt = pc.CreatedAt
	}

	knot := gutterIn
	ring := gutterIn
	thread := gutterIn
	if isOutgoing {
		knot = gutterOut
		ring = gutterOut
		thread = gutterOut
	}
	return peerSelvedgeState{
		mark:          client.ResolvePeerSelvedgeMark(dir, kind, steered),
		direction:     dir,
		isOutgoing:    isOutgoing,
		isBroadcast:   isBroadcast,
		headerCenterY: peerHeaderH / 2,
		headerBottomY: peerHeaderH,
		knot:          knot,
		ring:          ring,
		thread:        thread,
		live:          PeerRelayStitchColor(spec, kindFg),
		snag:          spec.Tokens.StatusApproval.Alpha(0.90),
		expanded:      opened,
		coupled:       coupling.Coupled,
		relayLive:     coupling.Live,
		hopKnots:      client.PeerHopKnots(hopDepth),
		strokeW:       GlyphStrokeWeight(spec.Dark) * 0.9,
		startedAt:     startedAt,
	}
}

// PeerCardCouplingForTest exposes the resolved Layer 1 PeerCoupling for a peer
// message inside the named session timeline for integration tests.
func (app *App) PeerCardCouplingForTest(sessionID, peerMsgID string) client.PeerCoupling {
	sid := strings.TrimSpace(sessionID)
	wantMsgID := strings.TrimSpace(peerMsgID)
	if sid == "" {
		return client.PeerCoupling{}
	}
	var th *threadItem
	if cur := app.activeThread(); cur != nil && cur.ID == sid {
		th = cur
	}
	if th == nil {
		for _, cand := range app.flatThreads {
			if cand != nil && cand.ID == sid {
				th = cand
				break
			}
		}
	}
	if th == nil {
		for _, pg := range app.projects {
			if pg == nil {
				continue
			}
			for _, cand := range pg.Threads {
				if cand != nil && cand.ID == sid {
					th = cand
					break
				}
			}
			if th != nil {
				break
			}
		}
	}
	if th == nil {
		return client.PeerCoupling{}
	}
	for i, m := range th.Messages {
		if m != nil && m.PeerCard != nil && strings.TrimSpace(m.PeerCard.MessageID) == wantMsgID {
			return peerCouplingFor(th, i)
		}
	}
	return client.PeerCoupling{}
}

// drawPeerSelvedge paints the Shuttle Column selvedge mark, weft string, hop
// beads, expanded docket tie-off thread, and coupled running stitch.
func drawPeerSelvedge(p *ui.Painter, r ui.Rect, st peerSelvedgeState, animate, reduceMotion, slow bool) {
	if r.W < peerGutterW-1 || r.H < 8 {
		return
	}
	knot := resolvePainterColor(p, st.knot)
	ring := resolvePainterColor(p, st.ring)
	thread := resolvePainterColor(p, st.thread)
	live := resolvePainterColor(p, st.live)
	snag := resolvePainterColor(p, st.snag)

	activeAnim := animate && !reduceMotion && !p.ReduceMotion() && st.relayLive
	if activeAnim {
		if slow {
			p.AnimationFrameRate(thinkingLoaderSlowFPS)
		} else {
			p.AnimationFrameRate(thinkingLoaderFPS)
		}
	}
	t := 0.0
	if activeAnim {
		t = math.Mod(thinkingAnimSeconds(p.Now())/peerRelayStitchPeriodSec, 1)
		if t < 0 {
			t += 1
		}
	}

	cx := r.X + peerShuttleCX
	bottom := r.Y + r.H
	headerBottom := r.Y + st.headerBottomY
	if st.headerBottomY <= 0 {
		headerBottom = r.Y + peerHeaderH
	}
	if headerBottom > bottom {
		headerBottom = bottom
	}
	cy := r.Y + st.headerCenterY
	if st.headerCenterY <= 0 {
		cy = r.Y + peerHeaderH/2
	}
	if cy > headerBottom {
		cy = headerBottom
	}
	if cy < r.Y {
		cy = r.Y
	}
	kr := peerKnotD / 2
	rr := peerRingD / 2
	edge := r.X + r.W
	lo := peerLaneOffset
	sw := st.strokeW
	if sw <= 0 {
		sw = GlyphStrokeDark * 0.9
	}

	direction := st.direction
	if direction == "" {
		switch st.mark {
		case client.PeerMarkDepart:
			direction = client.PeerDirectionOutgoing
		case client.PeerMarkSpanIn:
			direction = client.PeerDirectionBroadcastIn
		case client.PeerMarkSpanOut:
			direction = client.PeerDirectionBroadcastOut
		default:
			direction = client.PeerDirectionIncoming
		}
	}
	outgoing := st.isOutgoing || client.IsPeerDirectionOutgoing(direction)
	broadcast := st.isBroadcast || client.IsPeerDirectionBroadcast(direction)

	// 0. Breathing halo first (only while the coupled turn is live).
	if st.relayLive {
		a := float32(0.20)
		if activeAnim {
			a = 0.16 + 0.10*float32(0.5+0.5*math.Sin(2*math.Pi*t))
		}
		hd := peerKnotD + 4
		p.Fill(ui.Rect{X: cx - hd/2, Y: cy - hd/2, W: hd, H: hd}, knot.Alpha(a), hd/2)
	}

	// 1. Lane below the knot.
	markHalf := kr
	if st.mark == client.PeerMarkDepart || st.mark == client.PeerMarkSpanOut || (st.mark == client.PeerMarkSnag && outgoing) {
		markHalf = rr
	}
	belowStart := cy + markHalf + 1
	switch {
	case st.coupled: // running stitch into the assistant turn below
		if bottom > belowStart {
			var s ui.Path
			s.MoveTo(cx, belowStart).LineTo(cx, bottom)
			s.Dash(-float32(t)*(peerStitchOn+peerStitchOff), peerStitchOn, peerStitchOff)
			p.StrokePath(&s, sw, live)
		}
	case st.expanded: // solid thread + tie-off
		tieY := bottom - 4
		if tieY > belowStart {
			p.Line(cx, belowStart, cx, tieY, sw, thread)
			p.Line(cx-2.5, tieY, cx+2.5, tieY, sw, thread)
		}
	}

	// 2. Weft (the tag string) from the mark to the slip edge, with directional
	// arrowheads (single ›/‹ or double »/« for broadcast) independent of SNAG.
	wx0 := cx + markHalf + 0.5
	if edge > wx0 {
		p.Line(wx0, cy, edge, cy, peerWeftStroke, thread)
	}
	drawPeerWeftArrows(p, cy, edge, thread, outgoing, broadcast)

	// 2b. Broadcast warp dashed stitch inside the header band only, split
	// around the centre knot/ring so hollow rings remain crisp.
	if (broadcast || st.mark == client.PeerMarkSpanIn || st.mark == client.PeerMarkSpanOut) && headerBottom-0.5 > r.Y {
		gap := markHalf + 1.5
		if cy-gap > r.Y+0.5 {
			var topW ui.Path
			topW.MoveTo(cx, r.Y+0.5).LineTo(cx, cy-gap).Dash(0, 2.5, 3)
			p.StrokePath(&topW, sw, thread)
		}
		if headerBottom-0.5 > cy+gap {
			var botW ui.Path
			botW.MoveTo(cx, cy+gap).LineTo(cx, headerBottom-0.5).Dash(0, 2.5, 3)
			p.StrokePath(&botW, sw, thread)
		}
	}

	// 3. Mark (painted last so knots sit on top).
	switch st.mark {
	case client.PeerMarkArrive:
		var a ui.Path
		a.MoveTo(cx-lo, r.Y+0.5).QuadTo(cx-lo, cy, cx-kr, cy)
		p.StrokePathGradient(&a, sw, ui.LinearGradient{From: thread.Alpha(0), To: thread, Angle: 180})
		for i, u := range [2]float32{0.38, 0.66} { // relay hop beads along the curve
			if i >= st.hopKnots {
				break
			}
			bx, by := quadAt(cx-lo, r.Y+0.5, cx-lo, cy, cx-kr, cy, u)
			fillDot(p, bx, by, 2.2, knot.Alpha(0.75))
		}
		fillDot(p, cx, cy, peerKnotD, knot)
	case client.PeerMarkDepart:
		tailEnd := min(bottom-0.5, headerBottom-0.5)
		if tailEnd > cy {
			var d ui.Path
			d.MoveTo(cx-rr, cy).QuadTo(cx-lo, cy, cx-lo, tailEnd)
			p.StrokePathGradient(&d, sw, ui.LinearGradient{From: thread, To: thread.Alpha(0), Angle: 180})
		}
		ringDot(p, cx, cy, ring)
	case client.PeerMarkSpanIn:
		fillDot(p, cx, cy, peerKnotD, knot)
	case client.PeerMarkSpanOut:
		ringDot(p, cx, cy, ring)
	case client.PeerMarkSnag:
		var xPath ui.Path
		xPath.MoveTo(cx-4, cy-5).LineTo(cx+4, cy+5)
		xPath.MoveTo(cx+4, cy-5).LineTo(cx-4, cy+5)
		p.StrokePath(&xPath, sw*1.15, snag)
		fillDot(p, cx, cy, 3.5, snag)
	}
}

func drawPeerWeftArrows(p *ui.Painter, cy, edge float32, col style.Color, outgoing, broadcast bool) {
	if edge < 8 {
		return
	}
	const (
		arrowLen  = float32(2.5)
		arrowHalf = float32(2.5)
	)
	if !outgoing {
		tips := []float32{edge - 0.5}
		if broadcast {
			tips = append(tips, edge-3.7)
		}
		for _, tip := range tips {
			var a ui.Path
			a.MoveTo(tip-arrowLen, cy-arrowHalf).LineTo(tip, cy).LineTo(tip-arrowLen, cy+arrowHalf)
			p.StrokePath(&a, peerWeftStroke, col)
		}
		return
	}
	tips := []float32{edge - 3.2}
	if broadcast {
		tips = []float32{edge - 6.4, edge - 3.2}
	}
	for _, tip := range tips {
		var a ui.Path
		a.MoveTo(tip+arrowLen, cy-arrowHalf).LineTo(tip, cy).LineTo(tip+arrowLen, cy+arrowHalf)
		p.StrokePath(&a, peerWeftStroke, col)
	}
}

// peerCardOutlinePath builds a closed rounded-rectangle outline inset inside r
// (RadiusLG=8) for the compact unified peer card border and basting stitch.
func peerCardOutlinePath(r ui.Rect, inset float32) *ui.Path {
	x0, y0 := r.X+inset, r.Y+inset
	x1, y1 := r.X+r.W-inset, r.Y+r.H-inset
	if x1 <= x0 || y1 <= y0 {
		return &ui.Path{}
	}
	rad := peerCardRadius
	if maxRad := min((x1-x0)/2, (y1-y0)/2); rad > maxRad {
		rad = maxRad
	}
	if rad < 0 {
		rad = 0
	}
	k := float32(0.5523) * rad
	var p ui.Path
	p.MoveTo(x0+rad, y0).LineTo(x1-rad, y0).
		CubeTo(x1-rad+k, y0, x1, y0+rad-k, x1, y0+rad).
		CubeTo(x1, y0+rad+k, x1-rad+k, y1, x1-rad, y1).
		LineTo(x0+rad, y1).
		CubeTo(x0+rad-k, y1, x0, y0+rad+k, x0, y0+rad).
		CubeTo(x0, y0+rad-k, x0+rad-k, y0, x0+rad, y0).Close()
	return &p
}

// drawPeerRouteBridge paints the 36x12 expanded docket route bridge: muted weft
// line, lens-shaped shuttle in kindFg, and destination chevron or broadcast fan.
func drawPeerRouteBridge(p *ui.Painter, r ui.Rect, line, shuttle style.Color, broadcast bool) {
	drawPeerRouteBridgeProgress(p, r, line, shuttle, broadcast, 1.0)
}

// drawPeerRouteBridgeProgress paints the 36x12 route bridge at finite settle
// progress [0..1] for the 340ms Selvedge & Shuttle sweep.
func drawPeerRouteBridgeProgress(p *ui.Painter, r ui.Rect, line, shuttle style.Color, broadcast bool, progress float32) {
	if r.W < 14 || r.H < 6 {
		return
	}
	progress = clamp01f(progress)
	line = resolvePainterColor(p, line)
	shuttle = resolvePainterColor(p, shuttle)
	y := r.Y + r.H/2
	start := r.X + 1
	end := r.X + r.W - 1

	linePull := min(float32(1), progress*1.30)
	lineEnd := start + (end-3-start)*linePull
	if lineEnd > start {
		p.Line(start, y, lineEnd, y, 1, line)
	}

	cStart := r.X + 5
	cRest := r.X + r.W*0.45
	c := cStart + (cRest-cStart)*progress
	halfLen := 3.5 + 1.5*progress
	var lens ui.Path
	lens.MoveTo(c-halfLen, y).QuadTo(c, y-3, c+halfLen, y).QuadTo(c, y+3, c-halfLen, y).Close()
	p.FillPath(&lens, shuttle.Alpha(0.65+0.35*progress))

	destAlpha := 0.35 + 0.65*progress
	if broadcast { // fan out to "all threads"
		var fan ui.Path
		fan.MoveTo(end-7, y).LineTo(end, y-4)
		fan.MoveTo(end-7, y).LineTo(end, y)
		fan.MoveTo(end-7, y).LineTo(end, y+4)
		p.StrokePath(&fan, 1, line.Alpha(destAlpha))
	} else {
		var ch ui.Path
		ch.MoveTo(end-4, y-2.5).LineTo(end-0.5, y).LineTo(end-4, y+2.5)
		p.StrokePath(&ch, 1, line.Alpha(destAlpha))
	}
}

// drawPeerQuoteStitch paints the left running stitch inside a compact reply quote ribbon.
func drawPeerQuoteStitch(p *ui.Painter, r ui.Rect, col style.Color) {
	if r.W < 8 || r.H <= 5 {
		return
	}
	col = resolvePainterColor(p, col)
	var st ui.Path
	st.MoveTo(r.X+4, r.Y+2).LineTo(r.X+4, r.Y+r.H-2).Dash(0, 2, 2)
	p.StrokePath(&st, 1.4, col)
}

// drawPeerFileGlyph paints a folded-corner document icon inside an 8x10 box.
func drawPeerFileGlyph(p *ui.Painter, r ui.Rect, col style.Color) {
	if r.W < 6 || r.H < 6 {
		return
	}
	col = resolvePainterColor(p, col)
	x0, y0 := r.X+0.5, r.Y+0.5
	x1, y1 := r.X+r.W-0.5, r.Y+r.H-0.5
	foldX := x0 + (x1-x0)*5.0/8.0
	foldY := y0 + (y1-y0)*3.0/10.0
	var doc ui.Path
	doc.MoveTo(x0, y0).LineTo(foldX, y0).LineTo(x1, foldY).LineTo(x1, y1).LineTo(x0, y1).Close()
	doc.MoveTo(foldX, y0).LineTo(foldX, foldY).LineTo(x1, foldY)
	p.StrokePath(&doc, 1, col)
}

// quadAt evaluates quadratic Bezier B(u) = (1-u)^2*P0 + 2*(1-u)*u*P1 + u^2*P2.
func quadAt(x0, y0, cx, cy, x1, y1, u float32) (float32, float32) {
	inv := 1 - u
	return inv*inv*x0 + 2*inv*u*cx + u*u*x1, inv*inv*y0 + 2*inv*u*cy + u*u*y1
}

func fillDot(p *ui.Painter, cx, cy, d float32, c style.Color) {
	rad := d / 2
	p.Fill(ui.Rect{X: cx - rad, Y: cy - rad, W: d, H: d}, c, rad)
}

func ringDot(p *ui.Painter, cx, cy float32, c style.Color) {
	rr := peerRingD / 2
	p.Border(ui.Rect{X: cx - rr, Y: cy - rr, W: peerRingD, H: peerRingD}, c, peerRingStroke, rr)
}
