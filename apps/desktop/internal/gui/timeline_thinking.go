package gui

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	thinkingWeavePeriodSec = 1.65
	thinkingStaticPhase    = math.Pi / 6.0
	// assistantMetaRowH is the fixed height of the per-reply meta row
	// ([slot] Harness · Thinking 3s ›) that heads every assistant reply.
	assistantMetaRowH = float32(20)
	// assistantMetaSlot is the single 14px leading slot shared by the live
	// loader and the harness glyph, so the row never changes width.
	assistantMetaSlot = float32(14)
	// thinkingMetaFade is how long the "· Thinking Xs ›" fragment fades out when
	// a no-thinking harness turns its placeholder into the actual reply.
	thinkingMetaFade = 120 * time.Millisecond
	// thinkingLoaderFPS caps the loader; after thinkingLoaderSlowAfter it
	// drops to thinkingLoaderSlowFPS to save power on long thoughts.
	thinkingLoaderFPS       = 30
	thinkingLoaderSlowFPS   = 15
	thinkingLoaderSlowAfter = 30 * time.Second
)

// shouldAnimateThinking gates GPU repaint requests so headless tests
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

// formatThinkingElapsed renders a thinking duration: one decimal below 10s,
// whole seconds below a minute, "1m 12s" from a minute on.
func formatThinkingElapsed(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	switch {
	case d < 10*time.Second:
		return fmt.Sprintf("%.1fs", d.Seconds())
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	default:
		total := int(d.Seconds())
		return fmt.Sprintf("%dm %ds", total/60, total%60)
	}
}

// formatThoughtSeconds converts the projected ThoughtSec string ("1.4") to the
// same display format as the live timer; unparsable values pass through.
func formatThoughtSeconds(sec string) string {
	sec = strings.TrimSpace(sec)
	if sec == "" {
		return ""
	}
	v, err := strconv.ParseFloat(strings.TrimSuffix(sec, "s"), 64)
	if err != nil || v < 0 {
		return sec
	}
	return formatThinkingElapsed(time.Duration(v * float64(time.Second)))
}

func (app *App) formatThoughtHeaderLabel(now time.Time, msg *timelineMessage) string {
	m := app.msgs()
	if msg.ThoughtStreaming {
		if !msg.ThoughtStartedAt.IsZero() && !now.IsZero() {
			elapsed := now.Sub(msg.ThoughtStartedAt)
			if elapsed >= 100*time.Millisecond && elapsed < 24*time.Hour {
				return m.TimelineThinkingLiveElapsed(formatThinkingElapsed(elapsed))
			}
		}
		return m.TimelineThinkingLive()
	}
	if msg.ThoughtSec != "" {
		return m.TimelineThought(formatThoughtSeconds(msg.ThoughtSec))
	}
	return m.TimelineThoughtCompleted()
}

// assistantMetaState classifies the four meta-row states (signoff §2).
type assistantMetaState int

const (
	metaNoThought      assistantMetaState = iota // ◆ OMP
	metaStreaming                                // [loader] OMP · Thinking 3s ›
	metaThoughtDone                              // ◆ OMP · Thought 1.4s ›
	metaThoughtNoTimer                           // ◆ OMP · Thought (no body, not clickable)
)

func assistantMetaStateFor(msg *timelineMessage) assistantMetaState {
	switch {
	case msg.ThoughtStreaming:
		return metaStreaming
	case msg.ThoughtText != "":
		return metaThoughtDone
	case msg.ThoughtSec != "":
		return metaThoughtNoTimer
	default:
		return metaNoThought
	}
}

// metaFadeState remembers the last live placeholder label per thread so the
// fragment can fade out in place when a no-thinking harness starts replying.
type metaFadeState struct {
	label     string
	fadeStart time.Time
}

// renderAssistantHarnessAndThought renders the fixed 20px meta row that heads
// every assistant reply plus, when expanded, the verbatim thinking body.
func (app *App) renderAssistantHarnessAndThought(c *ui.Context, spec ThemeSpec, th *threadItem, msg *timelineMessage) {
	if msg == nil {
		return
	}
	t := c.Theme()
	now := c.Now()

	harnessKind := msg.Harness
	if harnessKind == "" && th != nil {
		harnessKind = th.Harness
	}
	_, displayName := harnessMarkAndShortName(harnessKind)
	state := assistantMetaStateFor(msg)
	labelText := app.formatThoughtHeaderLabel(now, msg)
	canToggle := state == metaStreaming || state == metaThoughtDone
	animate := app.shouldAnimateThinking(c)
	reduceMotion := c.Preferences().ReduceMotion
	tickElapsedOnly := !animate && !app.headless && !c.Instant() && !msg.ThoughtStartedAt.IsZero()
	slowLoader := !msg.ThoughtStartedAt.IsZero() && now.Sub(msg.ThoughtStartedAt) > thinkingLoaderSlowAfter

	// Placeholder fade bookkeeping (latest assistant reply of the thread only).
	threadKey := ""
	isLatest := false
	if th != nil && len(th.Messages) > 0 && th.Messages[len(th.Messages)-1] == msg {
		threadKey = th.ID
		isLatest = true
	}
	var fadeLabel string
	var fadeAlpha float32
	if isLatest {
		if app.metaFade == nil {
			app.metaFade = make(map[string]*metaFadeState)
		}
		switch {
		case state == metaStreaming && msg.ThoughtText == "":
			app.metaFade[threadKey] = &metaFadeState{label: labelText}
		case state == metaNoThought:
			if fs := app.metaFade[threadKey]; fs != nil {
				if !animate || now.IsZero() {
					delete(app.metaFade, threadKey)
					break
				}
				if fs.fadeStart.IsZero() {
					fs.fadeStart = now
				}
				fadeAlpha = 1 - float32(now.Sub(fs.fadeStart))/float32(thinkingMetaFade)
				if fadeAlpha <= 0 {
					delete(app.metaFade, threadKey)
					fadeAlpha = 0
				} else {
					fadeLabel = fs.label
				}
			}
		default:
			delete(app.metaFade, threadKey)
		}
	}

	arrow := "›"
	if msg.ThoughtOpen {
		arrow = "⌄"
	}

	ui.Row(c.Key(fmt.Sprintf("asst-meta-%d", msg.ID))).
		Height(assistantMetaRowH).
		AlignItems(ui.Center).
		Gap(Space1).
		Children(func() {
			// 1. Shared 14px slot: live loader while thinking/running tools/streaming, colored harness brand logo otherwise.
			slot := ui.Box(c.Key(fmt.Sprintf("asst-meta-slot-%d", msg.ID))).
				Size(assistantMetaSlot, assistantMetaSlot).
				Shrink(0).
				Center()
			if state == metaStreaming {
				accent := t.Accent
				muted := t.TextMuted
				strokeW := GlyphStrokeWeight(spec.Dark)
				slot.Draw(func(p *ui.Painter, r ui.Rect) {
					drawThinkingWeaveLoader(p, r, accent, muted, strokeW, animate, reduceMotion, slowLoader)
					if tickElapsedOnly {
						// Reduce Motion: keep the timer honest at 1Hz, no motion.
						p.After(time.Second)
					}
				})
			} else if sum := resolveMessageActivity(msg); sum.ActiveCount > 0 {
				if domItem, ok := dominantActiveActivityItem(sum); ok {
					loaderKind := activityLoaderKindFor(domItem.Category, domItem.Kind, domItem.Name)
					loaderAccent := activityLoaderAccentColor(spec, loaderKind)
					muted := t.TextMuted
					strokeW := GlyphStrokeWeight(spec.Dark)
					slowItem := !domItem.StartedAt.IsZero() && !now.IsZero() && now.Sub(domItem.StartedAt) > thinkingLoaderSlowAfter
					slot.Draw(func(p *ui.Painter, r ui.Rect) {
						drawActivityLoader(p, r, loaderKind, loaderAccent, muted, strokeW, animate, reduceMotion, slowItem)
					})
				} else {
					slot.Children(func() {
						renderBrandLogo(c, protocol.ResolveHarnessBrand(harnessKind), assistantMetaSlot).
							Label(displayName)
					})
				}
			} else if !msg.Done && strings.TrimSpace(msg.Content) != "" {
				accent := t.Accent
				muted := t.TextMuted
				slot.Draw(func(p *ui.Painter, r ui.Rect) {
					drawStreamingCursorLoader(p, r, accent, muted, animate, reduceMotion, false)
				})
			} else {
				slot.Children(func() {
					renderBrandLogo(c, protocol.ResolveHarnessBrand(harnessKind), assistantMetaSlot).
						Label(displayName)
				})
			}

			// 2. Harness name (quiet provenance; never Accent).
			ui.Text(c.Key(fmt.Sprintf("asst-harness-%d", msg.ID)), displayName).
				FontSize(12).
				SingleLine().
				Shrink(0).
				TextColor(t.TextMuted)

			// 3. Thinking fragment.
			if state == metaNoThought {
				if fadeLabel != "" && fadeAlpha > 0 {
					ui.Row(c.Key(fmt.Sprintf("asst-meta-fade-%d", msg.ID))).
						Gap(Space1).
						AlignItems(ui.Center).
						Opacity(fadeAlpha).
						Draw(func(p *ui.Painter, r ui.Rect) { p.After(16 * time.Millisecond) }).
						Children(func() {
							ui.Text(c, "·").FontSize(12).SingleLine().TextColor(t.TextMuted)
							ui.Text(c, fadeLabel+" ›").FontSize(12).FontFeatures("tnum").SingleLine().TextColor(t.TextMuted)
						})
				}
				return
			}
			ui.Text(c, "·").FontSize(12).SingleLine().Shrink(0).TextColor(t.TextMuted)
			labelCol := t.TextMuted
			if state == metaStreaming {
				labelCol = t.Text
			}
			if !canToggle {
				ui.Text(c, labelText).FontSize(12).FontFeatures("tnum").SingleLine().TextColor(labelCol)
				return
			}
			// Click target is the label + SpaceTight padding only (never the full row);
			// the negative margin keeps the text optically glued to the separator.
			btn := ui.Row(c.Key(fmt.Sprintf("thought-row-%d", msg.ID))).
				Role(ui.RoleButton).
				Expanded(msg.ThoughtOpen).
				Label(labelText).
				Focusable().
				KeepFocus().
				TabStop(false).
				Height(assistantMetaRowH).
				Padding(0, SpaceTight).
				Margin(0, 0, 0, -SpaceTight).
				Gap(Space1).
				Radius(RadiusSM).
				AlignItems(ui.Center).
				Cursor(ui.CursorPointer).
				Transition(transitionInteractiveColors())
			switch {
			case btn.Pressed():
				btn.Background(spec.Tokens.MenuSelectedBg)
			case btn.Hovered():
				btn.Background(t.SurfaceHover)
			}
			if btn.Clicked() {
				msg.ThoughtOpen = !msg.ThoughtOpen
				if msg.MsgKey != "" {
					app.thoughtExpanded[msg.MsgKey] = msg.ThoughtOpen
				}
			}
			btn.Children(func() {
				ui.Text(c, labelText).FontSize(12).FontFeatures("tnum").SingleLine().TextColor(labelCol)
				ui.Text(c, arrow).FontSize(12).SingleLine().TextColor(t.TextMuted)
			})
		})

	if !msg.ThoughtOpen || !canToggle {
		return
	}
	app.renderExpandedThoughtBody(c, spec, msg, animate)
}

// renderExpandedThoughtBody shows the verbatim reasoning with a static 1px
// hairline rail. No streaming border box, no shimmer, no skeleton.
func (app *App) renderExpandedThoughtBody(c *ui.Context, spec ThemeSpec, msg *timelineMessage, animate bool) {
	t := c.Theme()
	m := app.msgs()

	bodyCol := ui.Column(c.Key(fmt.Sprintf("thought-body-%d", msg.ID))).
		FillWidth().
		Gap(SpaceTight).
		Padding(Space1, SpaceSnug, Space1, Space3).
		Transition(transitionDisclosureBody())

	railCol := spec.Tokens.HairlineBorder
	bodyCol.Draw(func(p *ui.Painter, r ui.Rect) {
		if r.W <= 0 || r.H <= 4 {
			return
		}
		p.Fill(ui.Rect{X: r.X, Y: r.Y + 2, W: 1, H: r.H - 4}, railCol, 0)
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
		ui.Text(c, m.TimelineThinkingWaiting()).
			FontSize(12).
			TextColor(t.TextMuted)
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

// thinkingLoaderPhase returns the loader phase: time-driven only while the
// loader actually animates, a fixed resting phase otherwise, so static frames
// (headless, Instant, Reduce Motion) never drift between repaints.
func thinkingLoaderPhase(animate bool, now time.Time) float64 {
	if !animate {
		return thinkingStaticPhase
	}
	return (thinkingAnimSeconds(now) / thinkingWeavePeriodSec) * 2.0 * math.Pi
}

// drawThinkingWeaveLoader paints Skein's minimal braided-thread loader in a
// 14px slot: one thin sine trajectory plus up to three crisp Oklab beads
// gliding along it. No halos and no status-color mixing; capped at 30fps
// (15fps after 30s of thinking).
func drawThinkingWeaveLoader(
	p *ui.Painter,
	r ui.Rect,
	accent, muted ui.Color,
	strokeW float32,
	animate, reduceMotion, slow bool,
) {
	if r.W <= 2 || r.H <= 2 {
		return
	}
	if animate {
		if slow {
			p.AnimationFrameRate(thinkingLoaderSlowFPS)
		} else {
			p.AnimationFrameRate(thinkingLoaderFPS)
		}
	}
	phase := thinkingLoaderPhase(animate && !reduceMotion, p.Now())

	padX := float32(1)
	spanW := r.W - 2*padX
	cy := r.Y + r.H*0.5
	amp := r.H * 0.26

	const samples = 13
	var strand [samples][2]float32
	for i := 0; i < samples; i++ {
		u := float64(i) / float64(samples-1)
		env := math.Sin(u * math.Pi)
		x := r.X + padX + spanW*float32(u)
		y := cy + amp*float32(env*math.Sin(u*2.0*math.Pi-phase))
		strand[i] = [2]float32{x, y}
	}
	lineW := max(float32(0.9), strokeW*0.8)
	p.StrokePolyline(strand[:], lineW, accent.MixOklab(muted, 0.45).Alpha(0.55))

	for k := 0; k < 3; k++ {
		u := math.Mod(phase/(2.0*math.Pi)+float64(k)/3.0, 1.0)
		if u < 0 {
			u += 1
		}
		env := math.Sin(u * math.Pi)
		bx := r.X + padX + spanW*float32(u)
		by := cy + amp*float32(env*math.Sin(u*2.0*math.Pi-phase))
		d := 2.0 + 1.2*float32(env)
		col := accent.MixOklab(muted, float32(k)*0.22)
		p.Fill(ui.Rect{X: bx - d/2, Y: by - d/2, W: d, H: d}, col.Alpha(0.55+0.45*float32(env)), d/2)
	}
}
