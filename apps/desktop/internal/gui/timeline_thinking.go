package gui

import (
	"fmt"
	"math"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

const (
	thinkingWeavePeriodSec = 1.65
	thinkingRailPeriodSec  = 1.55
	thinkingSkelPeriodSec  = 1.45
	thinkingLoaderW        = float32(24)
	thinkingLoaderH        = float32(16)
	thinkingStaticPhase    = math.Pi / 6.0
)

// shouldAnimateThinking gates 60fps GPU repaint requests so headless tests
// terminate deterministically and OS ReduceMotion renders a calm static state.
func (app *App) shouldAnimateThinking(c *ui.Context) bool {
	return app.motionEnabled && !app.headless && !c.Instant() && !c.Preferences().ReduceMotion
}

func thinkingAnimSeconds(now time.Time) float64 {
	if now.IsZero() {
		return 0
	}
	// Wrap modulo 1 hour so trigonometric phase stays high-precision.
	ns := now.UnixNano() % int64(time.Hour)
	if ns < 0 {
		ns += int64(time.Hour)
	}
	return float64(ns) / float64(time.Second)
}

func clamp01f(v float32) float32 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func (app *App) formatThoughtHeaderLabel(now time.Time, msg *timelineMessage) string {
	m := app.msgs()
	if msg.ThoughtStreaming {
		if !msg.ThoughtStartedAt.IsZero() && !now.IsZero() {
			elapsed := now.Sub(msg.ThoughtStartedAt)
			if elapsed >= 100*time.Millisecond && elapsed < 24*time.Hour {
				return m.TimelineThinkingLiveElapsed(fmt.Sprintf("%.1f", elapsed.Seconds()))
			}
		}
		return m.TimelineThinkingLive()
	}
	if msg.ThoughtSec != "" {
		return m.TimelineThought(msg.ThoughtSec)
	}
	return m.TimelineThoughtCompleted()
}

// renderAssistantHarnessAndThought renders the quiet harness provenance header
// (原样搬运 harness) and interactive thinking disclosure (live GPU animation +
// collapsible verbatim thinking body) above an assistant reply.
func (app *App) renderAssistantHarnessAndThought(c *ui.Context, spec ThemeSpec, th *threadItem, msg *timelineMessage) {
	if msg == nil {
		return
	}
	t := c.Theme()

	// 1. Harness provenance header (e.g. ✦ Antigravity, ◈ Codex, ◆ OMP, ◎ OpenCode).
	harnessKind := msg.Harness
	if harnessKind == "" && th != nil {
		harnessKind = th.Harness
	}
	if harnessKind != "" {
		mark, displayName := harnessMarkAndShortName(harnessKind)
		ui.Row(c.Key(fmt.Sprintf("asst-harness-%d", msg.ID))).
			Gap(Space1).
			AlignItems(ui.Center).
			Children(func() {
				ui.Text(c, mark).
					FontSize(11).
					TextColor(t.Accent)
				ui.Text(c, displayName).
					FontSize(11).
					Bold().
					TextColor(t.TextMuted)
			})
	}

	// 2. Interactive thinking disclosure (shown while streaming or when thought data exists).
	if !msg.ThoughtStreaming && msg.ThoughtSec == "" && msg.ThoughtText == "" {
		return
	}

	labelText := app.formatThoughtHeaderLabel(c.Now(), msg)
	canToggle := msg.ThoughtStreaming || msg.ThoughtText != ""
	animate := app.shouldAnimateThinking(c)
	reduceMotion := c.Preferences().ReduceMotion
	tickElapsedOnly := !animate && !app.headless && !c.Instant() && !msg.ThoughtStartedAt.IsZero()
	arrow := "▸"
	if msg.ThoughtOpen {
		arrow = "▾"
	}

	thoughtRow := ui.Row(c.Key(fmt.Sprintf("thought-row-%d", msg.ID))).
		Role(ui.RoleButton).
		Expanded(msg.ThoughtOpen).
		Label(labelText).
		Focusable().
		KeepFocus().
		TabStop(false).
		Gap(SpaceTight).
		AlignItems(ui.Center).
		Transition(transitionInteractiveColors())
	if canToggle {
		thoughtRow.Cursor(ui.CursorPointer)
	}

	if msg.ThoughtStreaming {
		borderCol := spec.Tokens.HairlineBorder
		if thoughtRow.Hovered() || msg.ThoughtOpen {
			borderCol = spec.Tokens.ActiveBorder
		}
		bgCol := spec.Tokens.TrayBg
		if thoughtRow.Hovered() {
			bgCol = t.SurfaceHover
		}
		thoughtRow.
			Padding(Space1, SpaceSnug).
			Radius(RadiusLG).
			Background(bgCol).
			Border(1, borderCol)
	} else {
		thoughtRow.
			Padding(2, Space1).
			Radius(RadiusSM)
		if canToggle && thoughtRow.Hovered() {
			thoughtRow.Background(t.SurfaceHover)
		}
	}

	if thoughtRow.Clicked() && canToggle {
		msg.ThoughtOpen = !msg.ThoughtOpen
		if msg.MsgKey != "" {
			app.thoughtExpanded[msg.MsgKey] = msg.ThoughtOpen
		}
	}

	thoughtRow.Children(func() {
		if msg.ThoughtStreaming {
			loaderBox := ui.Box(c.Key(fmt.Sprintf("thought-loader-%d", msg.ID))).
				Size(thinkingLoaderW, thinkingLoaderH)
			accent := t.Accent
			working := spec.Tokens.StatusWorking
			muted := t.TextMuted
			strokeW := GlyphStrokeWeight(spec.Dark)
			loaderBox.Draw(func(p *ui.Painter, r ui.Rect) {
				drawThinkingWeaveLoader(p, r, accent, working, muted, strokeW, animate, reduceMotion)
				if tickElapsedOnly {
					p.After(250 * time.Millisecond)
				}
			})
			ui.Text(c, labelText).
				FontSize(12).
				Bold().
				TextColor(t.Text)
			ui.Text(c, arrow).
				FontSize(11).
				TextColor(t.TextMuted)
			return
		}
		ui.Text(c, arrow+" "+labelText).
			FontSize(12).
			TextColor(t.TextMuted)
	})

	if !msg.ThoughtOpen || (!msg.ThoughtStreaming && msg.ThoughtText == "") {
		return
	}

	app.renderExpandedThoughtBody(c, spec, msg, animate, reduceMotion)
}

func (app *App) renderExpandedThoughtBody(
	c *ui.Context,
	spec ThemeSpec,
	msg *timelineMessage,
	animate bool,
	reduceMotion bool,
) {
	t := c.Theme()
	m := app.msgs()

	bodyCol := ui.Column(c.Key(fmt.Sprintf("thought-body-%d", msg.ID))).
		FillWidth().
		Gap(SpaceTight).
		Padding(SpaceTight, SpaceSnug, SpaceTight, Space3).
		Transition(transitionDisclosureBody())

	borderCol := t.Border
	accent := t.Accent
	working := spec.Tokens.StatusWorking
	streaming := msg.ThoughtStreaming
	bodyCol.Draw(func(p *ui.Painter, r ui.Rect) {
		if r.W <= 0 || r.H <= 6 {
			return
		}
		rail := ui.Rect{
			X: r.X + 1,
			Y: r.Y + 3,
			W: 2.5,
			H: r.H - 6,
		}
		if streaming {
			drawThinkingShimmerRail(p, rail, borderCol, accent, working, animate, reduceMotion)
		} else {
			p.Fill(rail, borderCol, 1.25)
		}
	})

	mdOpts := ui.Local(bodyCol, "skein-thought-md-opts", func() markdown.Options {
		return markdown.Options{
			Reveal: &markdown.Reveal{Unit: markdown.ByWord},
			Theme:  &markdown.Theme{},
		}
	})
	syncThoughtMarkdownTheme(mdOpts.Theme, t, spec)

	bodyCol.Children(func() {
		if msg.ThoughtText != "" {
			mdKey := c.Key(fmt.Sprintf("thought-md-%d", msg.ID))
			if msg.ThoughtStreaming && animate {
				markdown.Stream(mdKey, msg.ThoughtText, mdOpts)
			} else {
				markdown.View(mdKey, msg.ThoughtText, mdOpts)
			}
			return
		}

		// Waiting for the first reasoning token: quiet prompt + staggered shimmer skeleton.
		ui.Text(c, m.TimelineThinkingWaiting()).
			FontSize(11).
			TextColor(t.TextMuted)
		skel := ui.Box(c.Key(fmt.Sprintf("thought-skeleton-%d", msg.ID))).
			FillWidth().
			MaxWidth(360).
			Height(34)
		skelBorder := t.Border
		skelAccent := t.Accent
		skelMuted := t.TextMuted
		skel.Draw(func(p *ui.Painter, r ui.Rect) {
			drawThinkingSkeleton(p, r, skelBorder, skelAccent, skelMuted, animate, reduceMotion)
		})
	})
}

func syncThoughtMarkdownTheme(dst *markdown.Theme, t *ui.Theme, spec ThemeSpec) {
	if dst == nil || t == nil {
		return
	}
	dst.FontSize = 12
	dst.LineHeight = 1.45
	dst.Text = t.TextMuted
	dst.Muted = t.TextMuted
	dst.Strong = t.Text
	dst.Link = t.Accent
	dst.Code = t.TextMuted
	dst.CodeBackground = spec.Tokens.TrayBg
	dst.CodeBlockBackground = spec.Tokens.TrayBg
	dst.CodeBlockBorder = spec.Tokens.HairlineBorder
	dst.QuoteBar = t.Border
	dst.QuoteText = t.TextMuted
	dst.Rule = spec.Tokens.HairlineBorder
	dst.BlockSpacing = 0.55
	dst.ItemSpacing = 0.2
}

type weaveBead struct {
	x, y  float32
	z     float64
	color ui.Color
}

// drawThinkingWeaveLoader paints Skein's signature harmonic braided-thread loader:
// twin tapered sine ribbons enclosing three depth-sorted Oklab luminous beads gliding
// along a figure-8 lemniscate weave with soft radial glows.
func drawThinkingWeaveLoader(
	p *ui.Painter,
	r ui.Rect,
	accent, working, muted ui.Color,
	strokeW float32,
	animate, reduceMotion bool,
) {
	if r.W <= 2 || r.H <= 2 {
		return
	}
	if animate {
		p.AnimationFrameRate(60)
	}

	phase := thinkingStaticPhase
	if !reduceMotion {
		sec := thinkingAnimSeconds(p.Now())
		phase = (sec / thinkingWeavePeriodSec) * 2.0 * math.Pi
	}

	padX := float32(2)
	spanW := r.W - 2*padX
	if spanW < 4 {
		spanW = r.W
		padX = 0
	}
	cx := r.X + r.W*0.5
	cy := r.Y + r.H*0.5
	amp := r.H * 0.28

	// 1. Twin tapered harmonic sine threads forming a delicate skein spindle.
	const samples = 15
	var strandA [samples][2]float32
	var strandB [samples][2]float32
	for i := 0; i < samples; i++ {
		u := float64(i) / float64(samples-1)
		env := math.Sin(u * math.Pi)
		x := r.X + padX + spanW*float32(u)
		yA := cy + amp*float32(env*math.Sin(u*2.0*math.Pi-phase))
		yB := cy - amp*float32(env*math.Sin(u*2.0*math.Pi-phase+0.55))
		strandA[i] = [2]float32{x, yA}
		strandB[i] = [2]float32{x, yB}
	}
	strandStroke := strokeW * 0.85
	if strandStroke < 0.9 {
		strandStroke = 0.9
	}
	p.StrokePolyline(strandA[:], strandStroke, accent.Alpha(0.32))
	p.StrokePolyline(strandB[:], strandStroke*0.85, working.MixOklab(muted, 0.35).Alpha(0.26))

	// 2. Three phase-offset luminous beads orbiting along an infinity braid (lemniscate).
	var beads [3]weaveBead
	rx := spanW * 0.40
	ry := r.H * 0.27
	for k := 0; k < 3; k++ {
		theta := phase + float64(k)*(2.0*math.Pi/3.0)
		bx := cx + rx*float32(math.Sin(theta))
		by := cy + ry*float32(math.Sin(2.0*theta))
		z := 0.5 + 0.5*math.Cos(theta) // 0 = far/back strand, 1 = near/front strand
		col := accent.MixOklab(working, float32(k)*0.35)
		if reduceMotion {
			// Calm balanced resting triad with gentle harmonic spacing.
			uStatic := 0.18 + 0.32*float32(k)
			bx = r.X + padX + spanW*uStatic
			by = cy
			if k == 1 {
				z = 0.92
			} else {
				z = 0.55
			}
		}
		beads[k] = weaveBead{x: bx, y: by, z: z, color: col}
	}

	// Sort 3 beads back-to-front by z so front beads cleanly weave over back beads.
	if beads[0].z > beads[1].z {
		beads[0], beads[1] = beads[1], beads[0]
	}
	if beads[1].z > beads[2].z {
		beads[1], beads[2] = beads[2], beads[1]
	}
	if beads[0].z > beads[1].z {
		beads[0], beads[1] = beads[1], beads[0]
	}

	for _, b := range beads {
		zf := float32(b.z)
		coreD := 2.4 + 1.5*zf
		haloD := coreD + 3.6
		haloRect := ui.Rect{
			X: b.x - haloD*0.5,
			Y: b.y - haloD*0.5,
			W: haloD,
			H: haloD,
		}
		haloAlpha := 0.14 + 0.22*zf
		if reduceMotion {
			haloAlpha = 0.16
		}
		p.FillRadialGradient(haloRect, ui.RadialGradient{
			Center: ui.Point{X: 0.5, Y: 0.5},
			Radius: haloD * 0.5,
			Oklab:  true,
			Stops: []ui.GradientStop{
				{Color: b.color.Alpha(haloAlpha), At: 0},
				{Color: b.color.Alpha(0), At: 1},
			},
		}, haloD*0.5)

		coreRect := ui.Rect{
			X: b.x - coreD*0.5,
			Y: b.y - coreD*0.5,
			W: coreD,
			H: coreD,
		}
		p.Fill(coreRect, b.color.Alpha(0.50+0.50*zf), coreD*0.5)
	}
}

// drawThinkingShimmerRail renders the expanded live thinking vertical rail:
// a quiet hairline track with a smooth luminous highlight gliding top-to-bottom.
func drawThinkingShimmerRail(
	p *ui.Painter,
	rail ui.Rect,
	borderCol, accent, working ui.Color,
	animate, reduceMotion bool,
) {
	if rail.W <= 0 || rail.H <= 0 {
		return
	}
	if animate {
		p.AnimationFrameRate(60)
	}
	radius := rail.W * 0.5
	p.Fill(rail, borderCol.Alpha(0.55), radius)

	if reduceMotion {
		p.FillGradient(rail, ui.LinearGradient{
			Angle: 180,
			Oklab: true,
			Stops: []ui.GradientStop{
				{Color: accent.Alpha(0.25), At: 0},
				{Color: accent.Alpha(0.65), At: 0.5},
				{Color: accent.Alpha(0.25), At: 1},
			},
		}, radius)
		return
	}

	sec := thinkingAnimSeconds(p.Now())
	// Smooth cycle from -0.25 to 1.25 so the pulse enters and exits gracefully.
	cycle := math.Mod(sec/thinkingRailPeriodSec, 1.0)
	head := float32(-0.25 + cycle*1.50)

	s0 := clamp01f(head - 0.24)
	s1 := clamp01f(head - 0.05)
	s2 := clamp01f(head + 0.04)
	s3 := clamp01f(head + 0.22)
	if s3 <= s0 {
		return
	}
	p.FillGradient(rail, ui.LinearGradient{
		Angle: 180,
		Oklab: true,
		Stops: []ui.GradientStop{
			{Color: working.Alpha(0), At: s0},
			{Color: working.Alpha(0.70), At: s1},
			{Color: accent.Alpha(0.95), At: s2},
			{Color: accent.Alpha(0), At: s3},
		},
	}, radius)
}

// drawThinkingSkeleton paints three staggered rounded shimmer bars when the user
// expands the live thinking drawer before the harness emits its first reasoning token.
func drawThinkingSkeleton(
	p *ui.Painter,
	r ui.Rect,
	borderCol, accent, muted ui.Color,
	animate, reduceMotion bool,
) {
	if r.W <= 8 || r.H <= 8 {
		return
	}
	if animate {
		p.AnimationFrameRate(60)
	}

	widths := [3]float32{0.88, 0.70, 0.48}
	barH := float32(6)
	gapY := float32(7)
	baseCol := borderCol.Alpha(0.45)
	shimmerTint := accent.MixOklab(muted, 0.45)

	var sweep float32
	if !reduceMotion {
		sec := thinkingAnimSeconds(p.Now())
		sweep = float32(math.Mod(sec/thinkingSkelPeriodSec, 1.0))
	}

	for i, wf := range widths {
		y := r.Y + float32(i)*(barH+gapY)
		if y+barH > r.Y+r.H+1 {
			break
		}
		bar := ui.Rect{
			X: r.X,
			Y: y,
			W: r.W * wf,
			H: barH,
		}
		p.Fill(bar, baseCol, barH*0.5)
		if reduceMotion {
			continue
		}
		// Stagger the horizontal shimmer band slightly per line for an organic wave.
		lineSweep := float32(math.Mod(float64(sweep)+float64(i)*0.14, 1.0))
		center := -0.25 + lineSweep*1.50
		s0 := clamp01f(center - 0.24)
		s1 := clamp01f(center)
		s2 := clamp01f(center + 0.24)
		if s2 <= s0 {
			continue
		}
		p.FillGradient(bar, ui.LinearGradient{
			Angle: 90,
			Oklab: true,
			Stops: []ui.GradientStop{
				{Color: shimmerTint.Alpha(0), At: s0},
				{Color: shimmerTint.Alpha(0.36), At: s1},
				{Color: shimmerTint.Alpha(0), At: s2},
			},
		}, barH*0.5)
	}
}
