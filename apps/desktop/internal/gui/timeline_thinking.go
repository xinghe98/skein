package gui

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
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
// Safe to call from reactive memos/bindings flushed outside a window frame.
func (app *App) shouldAnimateThinking() bool {
	return app.shouldAnimateThinkingIn(nil)
}

func (app *App) shouldAnimateThinkingIn(c *ui.Context) bool {
	if !app.motionEnabled || app.headless {
		return false
	}
	if c == nil {
		app.uiCtxMu.Lock()
		c = app.uiCtx
		app.uiCtxMu.Unlock()
	}
	if c == nil {
		return false
	}
	return !c.Instant() && !c.Preferences().ReduceMotion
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

// thoughtMdOpts is reused across expanded thinking disclosures so theme-synced
// markdown rendering avoids per-mount heap allocations.
var thoughtMdOpts = markdown.Options{
	Reveal: &markdown.Reveal{Unit: markdown.ByWord},
	Theme:  &markdown.Theme{},
}

// renderAssistantHarnessAndThought renders the fixed 20px meta row that heads
// every assistant reply plus, when expanded, the verbatim thinking body.
func (app *App) renderAssistantHarnessAndThought(_ ThemeSpec, th *threadItem, msg *timelineMessage) {
	c := ui.Current()
	if msg == nil {
		return
	}

	elapsedTick := ui.NewSignal(uint64(0))
	fadeLabelSig := ui.NewSignal("")
	fadeOpacity := ui.NewAnimated(float32(1), ui.Animation{
		Duration: thinkingMetaFade,
		Ease:     ui.EaseOut,
	})

	// Drive live thinking elapsed labels via c.After timers (which do not mark
	// FrameRequested while idle, keeping headless/ReduceMotion tests deterministic).
	type thoughtTimerKey struct {
		streaming bool
		hasStart  bool
		tick      uint64
	}
	ui.Watch(func() thoughtTimerKey {
		app.timelineRev.Get()
		return thoughtTimerKey{
			streaming: msg.ThoughtStreaming,
			hasStart:  !msg.ThoughtStartedAt.IsZero(),
			tick:      elapsedTick.Get(),
		}
	}, func(cur, _ thoughtTimerKey) {
		if !cur.streaming || !cur.hasStart {
			return
		}
		now := c.Now()
		if now.IsZero() {
			return
		}
		interval := 100 * time.Millisecond
		if now.Sub(msg.ThoughtStartedAt) >= 10*time.Second {
			interval = time.Second
		}
		cancel := c.After(interval, func() {
			elapsedTick.Set(elapsedTick.Peek() + 1)
		})
		ui.OnCleanup(cancel)
	})

	// Placeholder fade bookkeeping (latest assistant reply of the thread only).
	type metaFadeKey struct {
		state     assistantMetaState
		hasText   bool
		isLatest  bool
		animate   bool
		threadKey string
		label     string
	}
	ui.Watch(func() metaFadeKey {
		app.timelineRev.Get()
		app.themeRev.Get()
		st := assistantMetaStateFor(msg)
		isLatest := th != nil && len(th.Messages) > 0 && th.Messages[len(th.Messages)-1] == msg
		tk := ""
		if th != nil {
			tk = th.ID
		}
		lbl := ""
		if st == metaStreaming && msg.ThoughtText == "" {
			lbl = app.formatThoughtHeaderLabel(c.Now(), msg)
		}
		return metaFadeKey{
			state:     st,
			hasText:   msg.ThoughtText != "",
			isLatest:  isLatest,
			animate:   app.shouldAnimateThinkingIn(c),
			threadKey: tk,
			label:     lbl,
		}
	}, func(cur, _ metaFadeKey) {
		if !cur.isLatest {
			return
		}
		if app.metaFade == nil {
			app.metaFade = make(map[string]*metaFadeState)
		}
		switch {
		case cur.state == metaStreaming && !cur.hasText:
			app.metaFade[cur.threadKey] = &metaFadeState{label: cur.label}
			fadeLabelSig.Set("")
		case cur.state == metaNoThought:
			if fs := app.metaFade[cur.threadKey]; fs != nil {
				delete(app.metaFade, cur.threadKey)
				if !cur.animate {
					fadeLabelSig.Set("")
					return
				}
				fadeLabelSig.Set(fs.label)
				fadeOpacity.Jump(1)
				fadeOpacity.Set(0)
				cancel := c.After(thinkingMetaFade, func() {
					fadeLabelSig.Set("")
				})
				ui.OnCleanup(cancel)
			}
		default:
			delete(app.metaFade, cur.threadKey)
			fadeLabelSig.Set("")
		}
	})

	resolveHarness := func() (protocol.HarnessKind, string) {
		hk := msg.Harness
		if hk == "" && th != nil {
			hk = th.Harness
		}
		_, name := harnessMarkAndShortName(hk)
		return hk, name
	}

	labelTextFn := func() string {
		app.timelineRev.Get()
		app.themeRev.Get()
		elapsedTick.Get()
		return app.formatThoughtHeaderLabel(c.Now(), msg)
	}

	ui.Row().Key(fmt.Sprintf("asst-meta-%d", msg.ID)).
		Style(s.Height(assistantMetaRowH), s.Align(s.Center), s.Gap(Space1)).
		Children(func() {
			// 1. Shared 14px slot: live loader while thinking/running tools/streaming, colored harness brand logo otherwise.
			type metaSlotKey struct {
				mode         int // 0=brand, 1=thinking, 2=activity, 3=streaming
				loaderKind   activityLoaderKind
				harness      protocol.HarnessKind
				themeRev     uint64
				animate      bool
				reduceMotion bool
			}
			ui.Box().Key(fmt.Sprintf("asst-meta-slot-%d", msg.ID)).
				Style(s.Width(assistantMetaSlot), s.Height(assistantMetaSlot), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center)).
				Children(func() {
					ui.DynamicOn(func() metaSlotKey {
						app.timelineRev.Get()
						tRev := app.themeRev.Get()
						hk, _ := resolveHarness()
						anim := app.shouldAnimateThinkingIn(c)
						rm := c.Preferences().ReduceMotion
						st := assistantMetaStateFor(msg)
						if st == metaStreaming {
							return metaSlotKey{mode: 1, harness: hk, themeRev: tRev, animate: anim, reduceMotion: rm}
						}
						if sum := resolveMessageActivity(msg); sum.ActiveCount > 0 {
							if domItem, ok := dominantActiveActivityItem(sum); ok {
								return metaSlotKey{
									mode:         2,
									loaderKind:   activityLoaderKindFor(domItem.Category, domItem.Kind, domItem.Name),
									harness:      hk,
									themeRev:     tRev,
									animate:      anim,
									reduceMotion: rm,
								}
							}
						}
						if !msg.Done && strings.TrimSpace(msg.Content) != "" {
							return metaSlotKey{mode: 3, harness: hk, themeRev: tRev, animate: anim, reduceMotion: rm}
						}
						return metaSlotKey{mode: 0, harness: hk, themeRev: tRev, animate: anim, reduceMotion: rm}
					}, func(k metaSlotKey) {
						spec := app.currentTheme()
						_, displayName := harnessMarkAndShortName(k.harness)
						switch k.mode {
						case 1:
							accent := spec.UI.Accent
							muted := spec.UI.TextMuted
							strokeW := GlyphStrokeWeight(spec.Dark)
							ui.Box().Style(s.Width(assistantMetaSlot), s.Height(assistantMetaSlot)).
								Draw(func(p *ui.Painter, r ui.Rect) {
									slow := !msg.ThoughtStartedAt.IsZero() && !p.Now().IsZero() && p.Now().Sub(msg.ThoughtStartedAt) > thinkingLoaderSlowAfter
									drawThinkingWeaveLoader(p, r, accent, muted, strokeW, k.animate, k.reduceMotion, slow)
								})
						case 2:
							loaderAccent := activityLoaderAccentColor(spec, k.loaderKind)
							muted := spec.UI.TextMuted
							strokeW := GlyphStrokeWeight(spec.Dark)
							var startedAt time.Time
							if sum := resolveMessageActivity(msg); sum.ActiveCount > 0 {
								if domItem, ok := dominantActiveActivityItem(sum); ok {
									startedAt = domItem.StartedAt
								}
							}
							ui.Box().Style(s.Width(assistantMetaSlot), s.Height(assistantMetaSlot)).
								Draw(func(p *ui.Painter, r ui.Rect) {
									slow := !startedAt.IsZero() && !p.Now().IsZero() && p.Now().Sub(startedAt) > thinkingLoaderSlowAfter
									drawActivityLoader(p, r, k.loaderKind, loaderAccent, muted, strokeW, k.animate, k.reduceMotion, slow)
								})
						case 3:
							accent := spec.UI.Accent
							muted := spec.UI.TextMuted
							ui.Box().Style(s.Width(assistantMetaSlot), s.Height(assistantMetaSlot)).
								Draw(func(p *ui.Painter, r ui.Rect) {
									drawStreamingCursorLoader(p, r, accent, muted, k.animate, k.reduceMotion, false)
								})
						default:
							renderBrandLogo(protocol.ResolveHarnessBrand(k.harness), assistantMetaSlot).
								Label(displayName)
						}
					})
				})

			// 2. Harness name (quiet provenance; never Accent).
			ui.Text(func() string {
				app.timelineRev.Get()
				_, name := resolveHarness()
				return name
			}).Key(fmt.Sprintf("asst-harness-%d", msg.ID)).
				Style(s.FontSize(12), s.SingleLine(true), s.NoShrink(true), s.TextColor(s.Palette.TextMuted))

			// 3. Thinking fragment.
			type metaFragKey struct {
				state     assistantMetaState
				canToggle bool
			}
			ui.DynamicOn(func() metaFragKey {
				app.timelineRev.Get()
				st := assistantMetaStateFor(msg)
				return metaFragKey{
					state:     st,
					canToggle: st == metaStreaming || st == metaThoughtDone,
				}
			}, func(k metaFragKey) {
				if k.state == metaNoThought {
					ui.Show(func() bool { return fadeLabelSig.Get() != "" }, func() {
						ui.Row().Key(fmt.Sprintf("asst-meta-fade-%d", msg.ID)).
							Style(s.Gap(Space1), s.Align(s.Center), ui.LiveOpacity(fadeOpacity)).
							Children(func() {
								ui.Text("·").Style(s.FontSize(12), s.SingleLine(true), s.TextColor(s.Palette.TextMuted))
								ui.Text(func() string { return fadeLabelSig.Get() + " ›" }).
									Style(s.FontSize(12), s.FontFeatures("tnum"), s.SingleLine(true), s.TextColor(s.Palette.TextMuted))
							})
					})
					return
				}

				ui.Text("·").Style(s.FontSize(12), s.SingleLine(true), s.NoShrink(true), s.TextColor(s.Palette.TextMuted))
				labelCol := s.Palette.TextMuted
				if k.state == metaStreaming {
					labelCol = s.Palette.Text
				}
				if !k.canToggle {
					ui.Text(labelTextFn).Style(s.FontSize(12), s.FontFeatures("tnum"), s.SingleLine(true), s.TextColor(labelCol))
					return
				}

				// Click target is the label + SpaceTight padding only (never the full row);
				// the negative margin keeps the text optically glued to the separator.
				btn := ui.Row().Key(fmt.Sprintf("thought-row-%d", msg.ID)).
					Role(ui.RoleButton).
					Expanded(func() bool {
						app.timelineRev.Get()
						return msg.ThoughtOpen
					}).
					Label(labelTextFn).
					Focusable().
					KeepFocus().
					TabStop(false).
					Style(
						s.Height(assistantMetaRowH),
						s.Padding(0, SpaceTight),
						s.Margin(0, 0, 0, -SpaceTight),
						s.Gap(Space1),
						s.Radius(RadiusSM),
						s.Align(s.Center),
						s.Cursor(s.CursorPointer),
						transitionInteractiveColors().attr(),
						s.Dynamic(func() s.Attr {
							app.themeRev.Get()
							spec := app.currentTheme()
							return s.Of(
								s.Hover(s.Background(s.Palette.SurfaceHover)),
								s.Pressed(s.Background(spec.Tokens.MenuSelectedBg)),
							)
						}),
					)

				btn.OnClick(func() {
					msg.ThoughtOpen = !msg.ThoughtOpen
					if msg.MsgKey != "" {
						if app.thoughtExpanded == nil {
							app.thoughtExpanded = make(map[string]bool)
						}
						app.thoughtExpanded[msg.MsgKey] = msg.ThoughtOpen
					}
					app.notifyTimeline()
				})
				btn.Children(func() {
					ui.Text(labelTextFn).Style(s.FontSize(12), s.FontFeatures("tnum"), s.SingleLine(true), s.TextColor(labelCol))
					ui.Text(func() string {
						app.timelineRev.Get()
						if msg.ThoughtOpen {
							return "⌄"
						}
						return "›"
					}).Style(s.FontSize(12), s.SingleLine(true), s.TextColor(s.Palette.TextMuted))
				})
			})
		})

	type thoughtBodyKey struct {
		open     bool
		themeRev uint64
	}
	ui.DynamicOn(func() thoughtBodyKey {
		app.timelineRev.Get()
		st := assistantMetaStateFor(msg)
		canToggle := st == metaStreaming || st == metaThoughtDone
		return thoughtBodyKey{
			open:     msg.ThoughtOpen && canToggle,
			themeRev: app.themeRev.Get(),
		}
	}, func(k thoughtBodyKey) {
		if !k.open {
			return
		}
		app.renderExpandedThoughtBody(app.currentTheme(), msg, app.shouldAnimateThinkingIn(c))
	})
}

// renderExpandedThoughtBody shows the verbatim reasoning with a static 1px
// hairline rail. No streaming border box, no shimmer, no skeleton.
func (app *App) renderExpandedThoughtBody(spec ThemeSpec, msg *timelineMessage, _ bool) {
	c := ui.Current()
	t := spec.UI
	if t == nil {
		t = c.Theme()
	}
	syncThoughtMarkdownTheme(thoughtMdOpts.Theme, t, spec)

	bodyCol := ui.Column().Key(fmt.Sprintf("thought-body-%d", msg.ID)).
		Style(
			s.Width(s.Fill),
			s.Gap(SpaceTight),
			s.Padding(Space1, SpaceSnug, Space1, Space3),
			transitionDisclosureBody().attr(),
		)

	railCol := spec.Tokens.HairlineBorder
	bodyCol.Draw(func(p *ui.Painter, r ui.Rect) {
		if r.W <= 0 || r.H <= 4 {
			return
		}
		p.Fill(ui.Rect{X: r.X, Y: r.Y + 2, W: 1, H: r.H - 4}, railCol, 0)
	})

	bodyCol.Children(func() {
		ui.Show(func() bool {
			app.timelineRev.Get()
			return msg.ThoughtText != ""
		}, func() {
			markdown.Stream(
				func() string {
					app.timelineRev.Get()
					return msg.ThoughtText
				},
				func() bool {
					app.timelineRev.Get()
					return !msg.ThoughtStreaming || !app.shouldAnimateThinkingIn(c)
				},
				&thoughtMdOpts,
			)
		}, func() {
			ui.Text(func() string {
				app.themeRev.Get()
				return app.msgs().TimelineThinkingWaiting()
			}).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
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
	accent, muted s.Color,
	strokeW float32,
	animate, reduceMotion, slow bool,
) {
	if r.W <= 2 || r.H <= 2 {
		return
	}
	accent = resolvePainterColor(p, accent)
	muted = resolvePainterColor(p, muted)
	activeAnim := animate && !reduceMotion && !p.ReduceMotion()
	if activeAnim {
		if slow {
			p.AnimationFrameRate(thinkingLoaderSlowFPS)
		} else {
			p.AnimationFrameRate(thinkingLoaderFPS)
		}
	}
	phase := thinkingLoaderPhase(activeAnim, p.Now())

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
