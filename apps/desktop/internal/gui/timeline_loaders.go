package gui

import (
	"math"
	"reflect"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/internal/client"
)

const (
	gentleEllipsisPeriodSec  = 1.45
	bootSpinnerPeriodSec     = 0.95
	commandPulsePeriodSec    = 1.15
	scanRadarPeriodSec       = 1.35
	toolOrbitPeriodSec       = 1.40
	editShimmerPeriodSec     = 1.30
	subagentRelayPeriodSec   = 1.30
	streamingCursorPeriodSec = 1.20

	bootSpinnerStaticPhase = -math.Pi / 2.0
	commandStaticPhase     = 0.85
	scanStaticPhase      = -math.Pi / 3.0
	toolStaticPhase      = math.Pi / 4.0
	editStaticPhase      = 0.45 * 2.0 * math.Pi
	subagentStaticPhase  = 0.0
	streamingStaticPhase = math.Pi / 4.0
)

// activityLoaderKind identifies the semantic vector loader used for a
// non-thinking active state in the desktop timeline.
type activityLoaderKind int

const (
	activityLoaderCommand activityLoaderKind = iota
	activityLoaderScan
	activityLoaderTool
	activityLoaderEdit
	activityLoaderSubagent
	activityLoaderStreaming
)

// activityLoaderKindFor maps an ActivityCategory plus raw kind/name strings to
// a semantically distinct non-thinking loader kind.
func activityLoaderKindFor(cat client.ActivityCategory, kind, name string) activityLoaderKind {
	if cat == "" {
		cat = client.ClassifyActivityCategory(kind, name)
	}
	switch cat {
	case client.ActivityCategoryCommand:
		return activityLoaderCommand
	case client.ActivityCategoryEdit:
		return activityLoaderEdit
	case client.ActivityCategorySubagent:
		return activityLoaderSubagent
	default:
		if isScanActivityToken(kind) || isScanActivityToken(name) {
			return activityLoaderScan
		}
		return activityLoaderTool
	}
}

func isScanActivityToken(raw string) bool {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return false
	}
	switch s {
	case "read", "search", "web_search", "fetch", "grep", "glob", "find", "list", "ls", "view_file":
		return true
	}
	if strings.HasPrefix(s, "view_file") || strings.Contains(s, "web_search") {
		return true
	}
	tokens := strings.FieldsFunc(s, func(r rune) bool {
		return !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'))
	})
	for _, tok := range tokens {
		switch tok {
		case "read", "search", "fetch", "grep", "glob", "find", "list", "ls":
			return true
		}
	}
	return false
}

// activityLoaderAccentColor returns a theme-derived semantic accent color for
// each non-thinking loader kind. Zero raw color literals are used.
func activityLoaderAccentColor(spec ThemeSpec, kind activityLoaderKind) style.Color {
	fallback := spec.Tokens.StatusWorking
	if fallback.A == 0 && spec.UI != nil {
		fallback = spec.UI.Accent
	}
	switch kind {
	case activityLoaderCommand:
		return fallback
	case activityLoaderScan:
		if spec.Tokens.EffortMedium.A > 0 {
			return spec.Tokens.EffortMedium
		}
		if spec.StatusOverlay.A > 0 {
			return spec.StatusOverlay
		}
		return fallback
	case activityLoaderEdit:
		if spec.BadgeAddition.A > 0 {
			return spec.BadgeAddition
		}
		return fallback
	case activityLoaderSubagent:
		if spec.Tokens.StatusPlan.A > 0 {
			return spec.Tokens.StatusPlan
		}
		return fallback
	case activityLoaderTool, activityLoaderStreaming:
		if spec.UI != nil && spec.UI.Accent.A > 0 {
			return spec.UI.Accent
		}
		return fallback
	default:
		return fallback
	}
}

// dominantActiveActivityItem picks the most relevant currently active item in
// an ActivitySummary, preferring the latest active non-subagent item and
// falling back to the latest active subagent when only subagents are active.
func dominantActiveActivityItem(sum client.ActivitySummary) (client.ActivityItem, bool) {
	var latestSubagent client.ActivityItem
	hasSubagent := false
	for i := len(sum.Items) - 1; i >= 0; i-- {
		it := sum.Items[i]
		if !it.Active {
			continue
		}
		if it.Category != client.ActivityCategorySubagent {
			return it, true
		}
		if !hasSubagent {
			latestSubagent = it
			hasSubagent = true
		}
	}
	if hasSubagent {
		return latestSubagent, true
	}
	return client.ActivityItem{}, false
}

// activityLoaderFramePhase schedules GPU repaints only when actively animating
// outside OS ReduceMotion, and returns a deterministic static phase otherwise.
func activityLoaderFramePhase(p *ui.Painter, periodSec, staticPhase float64, animate, reduceMotion, slow bool) float64 {
	if !animate || reduceMotion || p.ReduceMotion() {
		return staticPhase
	}
	if slow {
		p.AnimationFrameRate(thinkingLoaderSlowFPS)
	} else {
		p.AnimationFrameRate(thinkingLoaderFPS)
	}
	return (thinkingAnimSeconds(p.Now()) / periodSec) * 2.0 * math.Pi
}

// resolvePainterColor resolves any symbolic style.Palette token against the
// painter's active theme before Oklab color mixing so blends never mix with black.
func resolvePainterColor(p *ui.Painter, col style.Color) style.Color {
	if t := p.Theme(); t != nil {
		return t.Resolve(col)
	}
	return col
}

// drawGentleEllipsisLoader paints a calm, unhurried three-dot breathing wave
// (`…`) for subtle in-flight states such as sent user bubbles. Under headless
// or ReduceMotion modes it renders a fixed deterministic resting trio with no
// frame scheduling.
func drawGentleEllipsisLoader(p *ui.Painter, r ui.Rect, col style.Color, animate, reduceMotion bool) {
	if r.W <= 2 || r.H <= 2 {
		return
	}
	d := min(float32(3.2), min(r.H*0.32, r.W*0.18))
	if d < 2.0 {
		d = 2.0
	}
	cx := r.X + r.W*0.5
	cy := r.Y + r.H*0.5
	step := min(float32(6.0), max(d+1.4, (r.W-d)/2.4))

	if !animate || reduceMotion || p.ReduceMotion() {
		staticAlphas := [3]float32{0.42, 0.64, 0.86}
		for i := 0; i < 3; i++ {
			bx := cx + float32(i-1)*step
			p.Fill(ui.Rect{X: bx - d/2, Y: cy - d/2, W: d, H: d}, col.Alpha(staticAlphas[i]), d/2)
		}
		return
	}

	p.AnimationFrameRate(thinkingLoaderFPS)
	phase := (thinkingAnimSeconds(p.Now()) / gentleEllipsisPeriodSec) * 2.0 * math.Pi
	for i := 0; i < 3; i++ {
		wave := 0.5 + 0.5*math.Sin(phase-float64(i)*(2.0*math.Pi/3.0))
		alpha := float32(0.26 + 0.64*wave)
		lift := float32(0.85 * wave)
		bx := cx + float32(i-1)*step
		by := cy + 0.425 - lift
		p.Fill(ui.Rect{X: bx - d/2, Y: by - d/2, W: d, H: d}, col.Alpha(alpha), d/2)
	}
}

// renderGentleEllipsisLoader mounts a compact status-role box painting the
// gentle animated ellipsis without visible status text. animate may be a plain
// bool or any reactive ui.BoolValue (*ui.Signal[bool], func() bool, *ui.Memo[bool]);
// when animate flips to false, the box repaints once and stops requesting frames.
func renderGentleEllipsisLoader[B ui.BoolValue](key string, col style.Color, accLabel string, animate B, reduceMotion bool) {
	box := ui.Box().Key(key).
		Role(ui.RoleStatus).Style(style.Width(22), style.Height(12)).
		Style(style.NoShrink(true))
	if accLabel != "" {
		box.Label(accLabel)
	}
	var readAnimate func() bool
	switch v := any(animate).(type) {
	case bool:
		readAnimate = func() bool { return v }
	case *ui.Signal[bool]:
		ui.Effect(func() {
			v.Get()
			box.Repaint()
		})
		readAnimate = v.Peek
	case *ui.Memo[bool]:
		ui.Effect(func() {
			v.Get()
			box.Repaint()
		})
		readAnimate = v.Peek
	case *ui.Async[bool]:
		ui.Effect(func() {
			v.Get()
			box.Repaint()
		})
		readAnimate = v.Peek
	case func() bool:
		ui.Effect(func() {
			v()
			box.Repaint()
		})
		readAnimate = func() bool { return ui.Untrack(v) }
	default:
		val := reflect.ValueOf(animate).Bool()
		readAnimate = func() bool { return val }
	}
	box.Draw(func(p *ui.Painter, r ui.Rect) {
		drawGentleEllipsisLoader(p, r, col, readAnimate(), reduceMotion)
	})
}

// drawBootSpinnerLoader paints a clean minimal circular loading ring for
// desktop startup initialization without visible status text or card chrome.
// Under headless or ReduceMotion modes it paints a fixed deterministic arc
// with zero frame scheduling.
func drawBootSpinnerLoader(
	p *ui.Painter,
	r ui.Rect,
	accent, muted style.Color,
	animate, reduceMotion bool,
) {
	if r.W <= 4 || r.H <= 4 {
		return
	}
	accent = resolvePainterColor(p, accent)
	muted = resolvePainterColor(p, muted)
	phase := activityLoaderFramePhase(p, bootSpinnerPeriodSec, bootSpinnerStaticPhase, animate, reduceMotion, false)

	cx := r.X + r.W*0.5
	cy := r.Y + r.H*0.5
	dim := min(r.W, r.H)
	strokeW := clampFloat32(dim*0.085, 1.8, 2.6)
	if dim <= 16 {
		strokeW = clampFloat32(dim*0.14, 1.2, 1.6)
	}
	rad := dim*0.5 - strokeW*0.75
	if rad <= 2 {
		return
	}

	p.Border(ui.Rect{X: cx - rad, Y: cy - rad, W: rad * 2, H: rad * 2}, muted.Alpha(0.22), strokeW, rad)

	const (
		arcSpan = 120.0 * math.Pi / 180.0
		segs    = 16
	)
	var arc [segs][2]float32
	for i := 0; i < segs; i++ {
		a := phase + arcSpan*float64(i)/float64(segs-1)
		arc[i] = [2]float32{
			cx + rad*float32(math.Cos(a)),
			cy + rad*float32(math.Sin(a)),
		}
	}
	arcCol := accent.Alpha(0.92)
	p.StrokePolyline(arc[:], strokeW, arcCol)
	for _, end := range [2][2]float32{arc[0], arc[segs-1]} {
		p.Fill(ui.Rect{X: end[0] - strokeW*0.5, Y: end[1] - strokeW*0.5, W: strokeW, H: strokeW}, arcCol, strokeW*0.5)
	}
}

// renderBootLoadingIndicator mounts a centered 28×28 status-role box painting
// only the minimal boot loading spinner (zero visible text).
func renderBootLoadingIndicator(key string, accent, muted style.Color, accLabel string, animate, reduceMotion bool) {
	box := ui.Box().Key(key).
		Role(ui.RoleStatus).
		Style(style.Width(28), style.Height(28), style.NoShrink(true))
	if accLabel != "" {
		box.Label(accLabel)
	}
	box.Draw(func(p *ui.Painter, r ui.Rect) {
		drawBootSpinnerLoader(p, r, accent, muted, animate, reduceMotion)
	})
}

// drawCommandPulseLoader paints 3 crisp vertical terminal telemetry bars rising
// and falling above a faint baseline to convey shell/command execution.
func drawCommandPulseLoader(
	p *ui.Painter,
	r ui.Rect,
	accent, muted style.Color,
	strokeW float32,
	animate, reduceMotion, slow bool,
) {
	if r.W <= 2 || r.H <= 2 {
		return
	}
	accent = resolvePainterColor(p, accent)
	muted = resolvePainterColor(p, muted)
	phase := activityLoaderFramePhase(p, commandPulsePeriodSec, commandStaticPhase, animate, reduceMotion, slow)

	padX := max(float32(1.0), r.W*0.10)
	padY := max(float32(1.0), r.H*0.10)
	baseH := max(float32(0.85), min(float32(1.2), strokeW*0.72))
	baseY := r.Y + r.H - padY - baseH
	availW := r.W - 2*padX
	if availW <= 2 {
		return
	}

	p.Fill(ui.Rect{X: r.X + padX, Y: baseY, W: availW, H: baseH}, muted.Alpha(0.32), baseH*0.5)

	barW := max(float32(1.8), min(float32(2.6), availW*0.21))
	gap := (availW - 3*barW) / 2
	maxBarH := max(float32(3.0), baseY-1.0-(r.Y+padY))
	minBarH := maxBarH * 0.26

	for k := 0; k < 3; k++ {
		wave := 0.5 + 0.5*math.Sin(phase-float64(k)*1.95)
		h := minBarH + (maxBarH-minBarH)*float32(wave)
		x := r.X + padX + float32(k)*(barW+gap)
		y := baseY - 1.0 - h
		col := accent.MixOklab(muted, float32(1.0-wave)*0.28).Alpha(0.55 + 0.45*float32(wave))
		p.Fill(ui.Rect{X: x, Y: y, W: barW, H: h}, col, barW*0.45)
	}
}

// drawScanRadarLoader paints a faint circular guide ring with a rotating 110°
// radar sweep arc and central focal dot for read/search/grep/fetch activities.
func drawScanRadarLoader(
	p *ui.Painter,
	r ui.Rect,
	accent, muted style.Color,
	strokeW float32,
	animate, reduceMotion, slow bool,
) {
	if r.W <= 2 || r.H <= 2 {
		return
	}
	accent = resolvePainterColor(p, accent)
	muted = resolvePainterColor(p, muted)
	phase := activityLoaderFramePhase(p, scanRadarPeriodSec, scanStaticPhase, animate, reduceMotion, slow)

	cx := r.X + r.W*0.5
	cy := r.Y + r.H*0.5
	rad := min(r.W, r.H)*0.5 - max(float32(1.2), strokeW*0.65)
	if rad <= 1.2 {
		return
	}

	ringW := max(float32(0.85), strokeW*0.65)
	p.Border(ui.Rect{X: cx - rad, Y: cy - rad, W: rad * 2, H: rad * 2}, muted.Alpha(0.30), ringW, rad)

	const (
		arcSpan = 110.0 * math.Pi / 180.0
		segs    = 10
	)
	var arc [segs][2]float32
	for i := 0; i < segs; i++ {
		a := phase + arcSpan*float64(i)/float64(segs-1)
		arc[i] = [2]float32{
			cx + rad*float32(math.Cos(a)),
			cy + rad*float32(math.Sin(a)),
		}
	}
	arcW := max(float32(1.15), strokeW*0.95)
	p.StrokePolyline(arc[:], arcW, accent.Alpha(0.92))

	tip := arc[segs-1]
	tipD := max(float32(1.8), min(float32(2.6), arcW*1.35))
	p.Fill(ui.Rect{X: tip[0] - tipD/2, Y: tip[1] - tipD/2, W: tipD, H: tipD}, accent.Alpha(0.98), tipD/2)

	dotD := max(float32(2.0), min(float32(2.8), rad*0.54))
	dotAlpha := float32(0.85)
	if animate && !reduceMotion {
		dotAlpha = 0.72 + 0.24*float32(0.5+0.5*math.Sin(phase*2.0))
	}
	p.Fill(ui.Rect{X: cx - dotD/2, Y: cy - dotD/2, W: dotD, H: dotD}, accent.MixOklab(muted, 0.15).Alpha(dotAlpha), dotD/2)
}

// drawToolOrbitLoader paints a central hub dot and two opposite beads orbiting
// cleanly around a hairline ring for MCP and general tool invocations.
func drawToolOrbitLoader(
	p *ui.Painter,
	r ui.Rect,
	accent, muted style.Color,
	strokeW float32,
	animate, reduceMotion, slow bool,
) {
	if r.W <= 2 || r.H <= 2 {
		return
	}
	accent = resolvePainterColor(p, accent)
	muted = resolvePainterColor(p, muted)
	phase := activityLoaderFramePhase(p, toolOrbitPeriodSec, toolStaticPhase, animate, reduceMotion, slow)

	cx := r.X + r.W*0.5
	cy := r.Y + r.H*0.5
	rad := min(r.W, r.H)*0.5 - 1.7
	if rad <= 1.2 {
		return
	}

	ringW := max(float32(0.8), strokeW*0.6)
	p.Border(ui.Rect{X: cx - rad, Y: cy - rad, W: rad * 2, H: rad * 2}, muted.Alpha(0.28), ringW, rad)

	hubD := max(float32(2.0), min(float32(2.8), rad*0.52))
	p.Fill(ui.Rect{X: cx - hubD/2, Y: cy - hubD/2, W: hubD, H: hubD}, accent.MixOklab(muted, 0.35).Alpha(0.70), hubD/2)

	d0 := max(float32(2.4), min(float32(3.2), rad*0.66))
	d1 := max(float32(2.0), d0*0.82)
	beads := [2]struct {
		angle float64
		size  float32
		col   style.Color
	}{
		{angle: phase, size: d0, col: accent.Alpha(0.96)},
		{angle: phase + math.Pi, size: d1, col: accent.MixOklab(muted, 0.25).Alpha(0.76)},
	}
	for _, b := range beads {
		bx := cx + rad*float32(math.Cos(b.angle))
		by := cy + rad*float32(math.Sin(b.angle))
		p.Fill(ui.Rect{X: bx - b.size/2, Y: by - b.size/2, W: b.size, H: b.size}, b.col, b.size/2)
	}
}

// drawEditShimmerLoader paints 3 stacked horizontal mini code lines whose
// active highlight sweeps progressively top-to-bottom and left-to-right.
func drawEditShimmerLoader(
	p *ui.Painter,
	r ui.Rect,
	accent, muted style.Color,
	strokeW float32,
	animate, reduceMotion, slow bool,
) {
	if r.W <= 2 || r.H <= 2 {
		return
	}
	accent = resolvePainterColor(p, accent)
	muted = resolvePainterColor(p, muted)
	phase := activityLoaderFramePhase(p, editShimmerPeriodSec, editStaticPhase, animate, reduceMotion, slow)

	u := math.Mod(phase/(2.0*math.Pi), 1.0)
	if u < 0 {
		u += 1.0
	}
	pos := u * 3.0

	padX := max(float32(1.0), r.W*0.08)
	padY := max(float32(1.4), r.H*0.14)
	fullW := r.W - 2*padX
	availH := r.H - 2*padY
	if fullW <= 2 || availH <= 3 {
		return
	}

	lineH := max(float32(1.5), min(float32(2.2), min(availH*0.24, strokeW*1.55)))
	gapY := (availH - 3*lineH) / 2
	widths := [3]float32{0.75, 1.0, 0.60}

	for i := 0; i < 3; i++ {
		w := fullW * widths[i]
		x := r.X + padX
		y := r.Y + padY + float32(i)*(lineH+gapY)
		p.Fill(ui.Rect{X: x, Y: y, W: w, H: lineH}, muted.Alpha(0.32), lineH*0.5)

		local := pos - float64(i)
		switch {
		case local >= 0 && local < 1.0:
			fillW := w * clamp01f(0.18+0.82*float32(local))
			p.Fill(ui.Rect{X: x, Y: y, W: fillW, H: lineH}, accent.Alpha(0.92), lineH*0.5)
		case local >= 1.0:
			fade := clamp01f(1.0 - float32(local-1.0)*0.45)
			p.Fill(ui.Rect{X: x, Y: y, W: w, H: lineH}, accent.MixOklab(muted, 0.35).Alpha(0.18+0.38*fade), lineH*0.5)
		}
	}
}

// drawSubagentRelayLoader paints two paired endpoint nodes linked by a hairline
// track with a glowing relay bead gliding smoothly back and forth between them.
func drawSubagentRelayLoader(
	p *ui.Painter,
	r ui.Rect,
	accent, muted style.Color,
	strokeW float32,
	animate, reduceMotion, slow bool,
) {
	if r.W <= 2 || r.H <= 2 {
		return
	}
	accent = resolvePainterColor(p, accent)
	muted = resolvePainterColor(p, muted)
	phase := activityLoaderFramePhase(p, subagentRelayPeriodSec, subagentStaticPhase, animate, reduceMotion, slow)

	cy := r.Y + r.H*0.5
	nodeD := max(float32(2.2), min(float32(3.0), r.H*0.24))
	leftX := r.X + nodeD*0.5 + 0.8
	rightX := r.X + r.W - nodeD*0.5 - 0.8
	if rightX <= leftX {
		return
	}

	trackW := max(float32(0.9), strokeW*0.72)
	p.Line(leftX, cy, rightX, cy, trackW, muted.Alpha(0.38))

	travel := float32(0.5 + 0.5*math.Sin(phase))
	leftGlow := clamp01f(1.0 - travel*1.6)
	rightGlow := clamp01f((travel - 0.375) * 1.6)

	p.Fill(
		ui.Rect{X: leftX - nodeD/2, Y: cy - nodeD/2, W: nodeD, H: nodeD},
		accent.MixOklab(muted, 0.35*(1.0-leftGlow)).Alpha(0.62+0.34*leftGlow),
		nodeD/2,
	)
	p.Fill(
		ui.Rect{X: rightX - nodeD/2, Y: cy - nodeD/2, W: nodeD, H: nodeD},
		accent.MixOklab(muted, 0.35*(1.0-rightGlow)).Alpha(0.62+0.34*rightGlow),
		nodeD/2,
	)

	bx := leftX + (rightX-leftX)*travel
	haloD := nodeD * 1.55
	p.Fill(ui.Rect{X: bx - haloD/2, Y: cy - haloD/2, W: haloD, H: haloD}, accent.Alpha(0.22), haloD/2)

	beadD := max(float32(2.4), min(float32(3.2), nodeD*1.05))
	p.Fill(ui.Rect{X: bx - beadD/2, Y: cy - beadD/2, W: beadD, H: beadD}, accent.Alpha(0.96), beadD/2)
}

// drawStreamingCursorLoader paints a soft breathing vertical pill bar centered
// in r to indicate active assistant streaming output.
func drawStreamingCursorLoader(
	p *ui.Painter,
	r ui.Rect,
	accent, muted style.Color,
	animate, reduceMotion, slow bool,
) {
	if r.W <= 2 || r.H <= 2 {
		return
	}
	accent = resolvePainterColor(p, accent)
	muted = resolvePainterColor(p, muted)
	phase := activityLoaderFramePhase(p, streamingCursorPeriodSec, streamingStaticPhase, animate, reduceMotion, slow)

	wave := float32(0.5 + 0.5*math.Sin(phase))
	barW := max(float32(2.2), min(float32(3.0), r.W*0.24))
	maxH := max(float32(5.0), r.H-2.0)
	barH := maxH * (0.76 + 0.24*wave)
	cx := r.X + r.W*0.5
	cy := r.Y + r.H*0.5
	col := accent.MixOklab(muted, (1.0-wave)*0.20).Alpha(0.42 + 0.54*wave)
	p.Fill(ui.Rect{X: cx - barW/2, Y: cy - barH/2, W: barW, H: barH}, col, barW/2)
}

// drawActivityLoader dispatches to the semantically appropriate non-thinking
// vector loader painter.
func drawActivityLoader(
	p *ui.Painter,
	r ui.Rect,
	kind activityLoaderKind,
	accent, muted style.Color,
	strokeW float32,
	animate, reduceMotion, slow bool,
) {
	switch kind {
	case activityLoaderCommand:
		drawCommandPulseLoader(p, r, accent, muted, strokeW, animate, reduceMotion, slow)
	case activityLoaderScan:
		drawScanRadarLoader(p, r, accent, muted, strokeW, animate, reduceMotion, slow)
	case activityLoaderEdit:
		drawEditShimmerLoader(p, r, accent, muted, strokeW, animate, reduceMotion, slow)
	case activityLoaderSubagent:
		drawSubagentRelayLoader(p, r, accent, muted, strokeW, animate, reduceMotion, slow)
	case activityLoaderStreaming:
		drawStreamingCursorLoader(p, r, accent, muted, animate, reduceMotion, slow)
	default:
		drawToolOrbitLoader(p, r, accent, muted, strokeW, animate, reduceMotion, slow)
	}
}
