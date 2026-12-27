package gui

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Motion timing and easing tokens for skein's MyGo Native UI transitions,
// derived single-source from design/tokens.json (generatedTokenMetrics.Motion)
// under the "张力织机·精密克制" (Taut Loom / Precision Restraint) aesthetic:
//   - Crisp exponential deceleration (EaseOutQuart / Quint / Expo), zero bounce.
//   - Interactive surfaces avoid Collapse: true so hit-testing and 920×580
//     layout bounds stay immediately responsive from frame 0; collapsible
//     disclosures use Collapse + Opacity so height unrolls cleanly and
//     automatically snaps under OS ReduceMotion.
//   - Every transition respects OS Preferences.ReduceMotion natively (spatial
//     motion disables while color and opacity fades remain smooth).
var (
	MotionDurationMicro        = motionMs(generatedTokenMetrics.Motion.MicroMs)
	MotionDurationFast         = motionMs(generatedTokenMetrics.Motion.FastMs)
	MotionDurationContent      = motionMs(generatedTokenMetrics.Motion.ContentMs)
	MotionDurationModal        = motionMs(generatedTokenMetrics.Motion.ModalMs)
	MotionDurationExitFast     = motionMs(generatedTokenMetrics.Motion.ExitFastMs)
	MotionDurationExitModal    = motionMs(generatedTokenMetrics.Motion.ExitModalMs)
	MotionDurationRouteEnter   = motionMs(generatedTokenMetrics.Motion.RouteEnterMs)
	MotionDurationRouteExit    = motionMs(generatedTokenMetrics.Motion.RouteExitMs)
	MotionDurationTabEnter     = motionMs(generatedTokenMetrics.Motion.TabEnterMs)
	MotionDurationTabExit      = motionMs(generatedTokenMetrics.Motion.TabExitMs)
	MotionDurationToastEnter   = motionMs(generatedTokenMetrics.Motion.ToastEnterMs)
	MotionDurationToastExit    = motionMs(generatedTokenMetrics.Motion.ToastExitMs)
	MotionDurationShuttleSweep = motionMs(generatedTokenMetrics.Motion.ShuttleSweepMs)
	MotionStaggerStep          = motionMs(generatedTokenMetrics.Motion.StaggerStepMs)
	MotionStaggerMaxItems      = generatedTokenMetrics.Motion.StaggerMaxItems

	easeOutQuartFn = cubicBezierFromToken(generatedTokenMetrics.Motion.EaseOutQuart)
	easeOutQuintFn = cubicBezierFromToken(generatedTokenMetrics.Motion.EaseOutQuint)
	easeOutExpoFn  = cubicBezierFromToken(generatedTokenMetrics.Motion.EaseOutExpo)
)

func motionMs(ms int) time.Duration {
	if ms <= 0 {
		return 0
	}
	return time.Duration(ms) * time.Millisecond
}

func cubicBezierFromToken(pts [4]float32) ui.Easing {
	return ui.CubicBezier(pts[0], pts[1], pts[2], pts[3])
}

func motionEaseOutQuart() ui.Easing { return easeOutQuartFn }
func motionEaseOutQuint() ui.Easing { return easeOutQuintFn }
func motionEaseOutExpo() ui.Easing  { return easeOutExpoFn }

// surfaceTokens returns the current theme's semantic SurfaceTokens.
func (app *App) surfaceTokens() SurfaceTokens {
	return app.currentTheme().Tokens
}

// motionTransition is the 1.0 form of an ui.Transition plus optional enter and
// exit poses. Attach it with attr().
type motionTransition struct {
	Colors, Opacity, Radius, Pose, ClipInset, Position, Flip, ScaleContent bool
	Match                                                                  any
	Animation                                                              ui.Animation
	Delay                                                                  time.Duration
	ExitDuration                                                           time.Duration
	ExitDelay                                                              time.Duration
	ExitEase                                                               ui.Easing
	Enter, Exit                                                            []s.Attr
}

func (m motionTransition) attr() s.Attr {
	anim := m.Animation
	if anim.Delay == 0 && m.Delay != 0 {
		anim.Delay = m.Delay
	}
	attrs := []s.Attr{ui.Animate(&ui.Transition{
		Colors:       m.Colors,
		Opacity:      m.Opacity,
		Radius:       m.Radius,
		Pose:         m.Pose,
		ClipInset:    m.ClipInset,
		Position:     m.Position,
		Flip:         m.Flip,
		ScaleContent: m.ScaleContent,
		Match:        m.Match,
		Animation:    anim,
		ExitDuration: m.ExitDuration,
		ExitDelay:    m.ExitDelay,
		ExitEase:     m.ExitEase,
	})}
	if len(m.Enter) > 0 {
		attrs = append(attrs, s.Enter(m.Enter...))
	}
	if len(m.Exit) > 0 {
		attrs = append(attrs, s.Exit(m.Exit...))
	}
	return s.Of(attrs...)
}

func fadePose(y, scale float32) []s.Attr {
	attrs := []s.Attr{s.Opacity(0)}
	if y != 0 {
		attrs = append(attrs, s.Y(y))
	}
	if scale != 0 && scale != 1 {
		attrs = append(attrs, s.Scale(scale))
	}
	return attrs
}

// transitionInteractiveColors smoothly interpolates background and border color
// changes in Oklab space without moving layout bounds.
func transitionInteractiveColors() motionTransition {
	return motionTransition{
		Colors: true,
		Animation: ui.Animation{
			Duration: MotionDurationMicro,
			Ease:     motionEaseOutQuart(),
			Oklab:    true,
		},
	}
}

// transitionInteractiveColorsOpacity smoothly interpolates both Oklab colors
// and hover-revealed control opacity (e.g. quiet toast dismiss buttons).
func transitionInteractiveColorsOpacity() motionTransition {
	return motionTransition{
		Colors:  true,
		Opacity: true,
		Animation: ui.Animation{
			Duration: MotionDurationMicro,
			Ease:     motionEaseOutQuart(),
			Oklab:    true,
		},
	}
}

// transitionHoverRevealAsymmetric applies asymmetric hover-intent dwell timing
// (HoverEnterDelay on reveal, HoverLeaveDelay on exit) so incidental pointer
// sweeps never flash secondary controls while deliberate hovers linger cleanly.
func transitionHoverRevealAsymmetric() motionTransition {
	return motionTransition{
		Colors:  true,
		Opacity: true,
		Animation: ui.Animation{
			Duration: MotionDurationMicro,
			Delay:    HoverEnterDelay,
			Ease:     motionEaseOutQuart(),
			Oklab:    true,
		},
		Delay:        HoverEnterDelay,
		ExitDuration: MotionDurationMicro,
		ExitDelay:    HoverLeaveDelay,
		ExitEase:     motionEaseOutQuart(),
	}
}

// transitionOpacityFast smoothly interpolates paint-only opacity changes
// (e.g. stale-while-revalidate content dimming) with zero spatial shift.
func transitionOpacityFast() motionTransition {
	return motionTransition{
		Opacity: true,
		Animation: ui.Animation{
			Duration: MotionDurationMicro,
			Ease:     motionEaseOutQuart(),
		},
	}
}

// transitionCardInteractive smoothly interpolates card background/border colors
// in Oklab space alongside paint-only GPU pose transforms (such as tactile press
// scale detents and disclosure chevron rotation). MyGo automatically disables
// spatial pose under OS ReduceMotion while keeping Oklab color fades intact.
func transitionCardInteractive() motionTransition {
	return motionTransition{
		Colors: true,
		Pose:   true,
		Animation: ui.Animation{
			Duration: MotionDurationMicro,
			Ease:     motionEaseOutQuart(),
			Oklab:    true,
		},
	}
}

// transitionModalBackdrop fades a modal scrim (and its ghost snapshot on close)
// cleanly while preserving immediate pointer/focus pass-through during exit.
func transitionModalBackdrop() motionTransition {
	return motionTransition{
		Colors:       true,
		Opacity:      true,
		Animation:    ui.Animation{Duration: MotionDurationModal, Ease: motionEaseOutQuint(), Oklab: true},
		ExitDuration: MotionDurationExitModal,
		ExitEase:     motionEaseOutQuart(),
		Enter:        fadePose(0, 0),
		Exit:         fadePose(0, 0),
	}
}

// modalPanelEnterPose defines the subtle initial elevation and scale for modal
// panels before springing cleanly to rest.
func modalPanelEnterPose() s.Transform {
	return s.Transform{
		Y:     6,
		Scale: 0.985,
	}
}

// motionModalSpring returns a critically damped spring (Bounce: 0) for crisp
// modal panel entrances without overshoot.
func motionModalSpring() ui.Animation {
	return ui.Animation{
		Spring: ui.SpringOptions{
			Duration: MotionDurationModal,
			Bounce:   float64(generatedTokenMetrics.Motion.SpringBounce),
		},
	}
}

// animateEnterPose runs a paint-only GPU pose entrance the first time an element
// mounts, including inside newly created ui.Split panes where CSS-style s.Enter
// skips nested children of unlaid parents. Under OS ReduceMotion, spatial offsets
// and scale are stripped and only opacity fades in.
func animateEnterPose(el ui.Element, from s.Transform, anim ui.Animation) ui.Element {
	c := ui.Current()
	if c.Instant() {
		return el
	}
	reduce := ui.Untrack(func() bool { return c.Preferences().ReduceMotion })
	if reduce {
		from = s.Transform{}
	}
	fadeAnim := anim
	fadeAnim.NonMotion = true
	op := ui.NewAnimated(0, fadeAnim)
	attrs := []s.Attr{ui.LiveOpacity(op)}
	var ax, ay, as *ui.Animated
	if !reduce {
		var pose ui.AnimatedPose
		hasPose := false
		if from.X != 0 {
			ax = ui.NewAnimated(from.X, anim)
			pose.X = ax
			hasPose = true
		}
		if from.Y != 0 {
			ay = ui.NewAnimated(from.Y, anim)
			pose.Y = ay
			hasPose = true
		}
		if from.Scale != 0 && from.Scale != 1 {
			as = ui.NewAnimated(from.Scale, anim)
			pose.Scale = as
			hasPose = true
		}
		if hasPose {
			attrs = append(attrs, ui.LivePose(pose))
		}
	}
	alive := true
	ui.OnCleanup(func() { alive = false })
	c.Post(func() {
		if !alive {
			return
		}
		op.Animate(1, fadeAnim)
		if ax != nil {
			ax.Animate(0, anim)
		}
		if ay != nil {
			ay.Animate(0, anim)
		}
		if as != nil {
			as.Animate(1, anim)
		}
	})
	return el.Style(attrs...)
}

// animateModalPanelEnter adds a subtle spring rise + scale entrance to a modal
// dialog panel whose parent backdrop handles opacity fade-in and fade-out.
func animateModalPanelEnter(panel ui.Element) ui.Element {
	return animateEnterPose(panel, modalPanelEnterPose(), motionModalSpring())
}

// animatePanelSlideEnter glides a toggled workspace pane (sidebar, right review
// panel, or bottom terminal drawer) into place. A pane that is not enabled yet
// is left still.
func animatePanelSlideEnter(enabled bool, el ui.Element, dx, dy float32) ui.Element {
	if !enabled || ui.Current().Instant() {
		return el
	}
	return animateEnterPose(el, s.Transform{X: dx, Y: dy}, ui.Animation{
		Duration: MotionDurationFast,
		Ease:     motionEaseOutQuint(),
	})
}

// transitionPopover animates anchored popovers (Commit, Merge-Back) with
// direction-aware Flip so panels opening above their anchor glide upward.
func transitionPopover() motionTransition {
	return motionTransition{
		Colors:       true,
		Opacity:      true,
		Pose:         true,
		Flip:         true,
		Animation:    ui.Animation{Duration: MotionDurationFast, Ease: motionEaseOutQuint(), Oklab: true},
		ExitDuration: MotionDurationExitFast,
		ExitEase:     motionEaseOutQuart(),
		Enter:        fadePose(-5, 0.985),
		Exit:         fadePose(-3, 0.985),
	}
}

// transitionToast animates top-right Zeron-styled feedback toasts gliding down
// into the stack and subtly scaling/fading out on dismiss.
func transitionToast() motionTransition {
	return motionTransition{
		Colors:       true,
		Opacity:      true,
		Pose:         true,
		Animation:    ui.Animation{Duration: MotionDurationToastEnter, Ease: motionEaseOutExpo(), Oklab: true},
		ExitDuration: MotionDurationToastExit,
		ExitEase:     motionEaseOutQuart(),
		Enter:        fadePose(-8, 0.985),
		Exit:         fadePose(-4, 0.97),
	}
}

// transitionOverlayBar animates bottom-anchored transient overlays (:command,
// which-key sheet, flash jump status).
func transitionOverlayBar() motionTransition {
	return motionTransition{
		Colors:       true,
		Opacity:      true,
		Pose:         true,
		Animation:    ui.Animation{Duration: MotionDurationFast, Ease: motionEaseOutQuint(), Oklab: true},
		ExitDuration: MotionDurationExitFast,
		ExitEase:     motionEaseOutQuart(),
		Enter:        fadePose(5, 0),
		Exit:         fadePose(3, 0),
	}
}

// transitionInlineBanner animates top-anchored inline alerts and bars
// (diagnostic banner, timeline search bar, modal validation banners).
func transitionInlineBanner() motionTransition {
	return motionTransition{
		Colors:       true,
		Opacity:      true,
		Pose:         true,
		Animation:    ui.Animation{Duration: MotionDurationFast, Ease: motionEaseOutQuint(), Oklab: true},
		ExitDuration: MotionDurationExitFast,
		ExitEase:     motionEaseOutQuart(),
		Enter:        fadePose(-4, 0),
		Exit:         fadePose(-3, 0),
	}
}

// transitionInlineTray animates bottom/composer-docked trays and floating pills
// (approval banner, plan tray, queue tray, session error card, diff note card,
// and Needs-You jump pill).
func transitionInlineTray() motionTransition {
	return motionTransition{
		Colors:       true,
		Opacity:      true,
		Pose:         true,
		Animation:    ui.Animation{Duration: MotionDurationFast, Ease: motionEaseOutQuint(), Oklab: true},
		ExitDuration: MotionDurationExitFast,
		ExitEase:     motionEaseOutQuart(),
		Enter:        fadePose(4, 0),
		Exit:         fadePose(3, 0),
	}
}

// transitionDisclosureBody animates collapsible inline bodies (thought folds,
// tool/worklog lists, expanded plan steps, ledger drawers, and project lists)
// with smooth height/clip collapse + opacity reveal. Under OS ReduceMotion,
// MyGo automatically disables Collapse and spatial Y travel while preserving
// clean opacity fades and immediate layout bounds.
func transitionDisclosureBody() motionTransition {
	return motionTransition{
		Colors:       true,
		Opacity:      true,
		Pose:         true,
		ClipInset:    true,
		Animation:    ui.Animation{Duration: MotionDurationTabEnter, Ease: motionEaseOutQuint(), Oklab: true},
		ExitDuration: MotionDurationTabExit,
		ExitEase:     motionEaseOutQuart(),
		Enter:        []s.Attr{s.Collapse(true), s.Opacity(0), s.Y(-2)},
		Exit:         []s.Attr{s.Collapse(true), s.Opacity(0), s.Y(-2)},
	}
}

// transitionViewCrossfade animates in-place content switches (Settings pages,
// Right Panel Diff/Files/Plan tabs, Sidebar Attention/Projects views).
func transitionViewCrossfade() motionTransition {
	return motionTransition{
		Colors:       true,
		Opacity:      true,
		Pose:         true,
		Animation:    ui.Animation{Duration: MotionDurationTabEnter, Ease: motionEaseOutQuint(), Oklab: true},
		ExitDuration: MotionDurationTabExit,
		ExitEase:     motionEaseOutQuart(),
		Enter:        fadePose(3, 0),
		Exit:         fadePose(0, 0),
	}
}

// transitionShellFade crossfades full-shell swaps (Workspace <-> Settings)
// cleanly in place without shifting viewport geometry.
func transitionShellFade() motionTransition {
	return motionTransition{
		Colors:       true,
		Opacity:      true,
		Animation:    ui.Animation{Duration: MotionDurationRouteEnter, Ease: motionEaseOutQuint(), Oklab: true},
		ExitDuration: MotionDurationRouteExit,
		ExitEase:     motionEaseOutQuart(),
		Enter:        fadePose(0, 0),
		Exit:         fadePose(0, 0),
	}
}

// transitionMatchIndicator animates a sliding Match indicator highlight or rail
// across segmented controls, tab strips, and navigation lists. MyGo skips
// Match spatial travel automatically under OS ReduceMotion.
func transitionMatchIndicator(matchKey any) motionTransition {
	return motionTransition{
		Colors:   true,
		Opacity:  true,
		Radius:   true,
		Position: true,
		Match:    matchKey,
		Animation: ui.Animation{
			Duration: MotionDurationTabEnter,
			Ease:     motionEaseOutQuint(),
			Oklab:    true,
		},
	}
}

// transitionSidebarRow animates sidebar thread rows smoothly when reordering
// within or transitioning across Attention / Projects / Recent groups, while
// preserving interactive Oklab color & press scale detents.
func transitionSidebarRow() motionTransition {
	return motionTransition{
		Colors:       true,
		Opacity:      true,
		Pose:         true,
		Position:     true,
		Animation:    ui.Animation{Duration: MotionDurationFast, Ease: motionEaseOutQuint(), Oklab: true},
		ExitDuration: MotionDurationExitFast,
		ExitEase:     motionEaseOutQuart(),
		Enter:        fadePose(-3, 0),
		Exit:         fadePose(0, 0),
	}
}

// transitionTimelineEntry animates newly appended timeline messages and thread
// switches with a subtle fade and Y settle. ui.List automatically suppresses
// Enter on rows scrolled into view, and omitting Exit prevents stale ghosts on
// thread switch.
func transitionTimelineEntry() motionTransition {
	return motionTransition{
		Colors:    true,
		Opacity:   true,
		Pose:      true,
		Animation: ui.Animation{Duration: MotionDurationFast, Ease: motionEaseOutQuint(), Oklab: true},
		Enter:     fadePose(4, 0),
	}
}

// transitionComposerActionPrimary morphs the primary composer CTA cleanly
// between Send <-> Stop <-> Steer <-> Queue using Match geometry + ScaleContent.
func transitionComposerActionPrimary(matchKey any) motionTransition {
	return motionTransition{
		Colors:       true,
		Opacity:      true,
		Radius:       true,
		Pose:         true,
		Position:     true,
		ScaleContent: true,
		Match:        matchKey,
		Animation: ui.Animation{
			Duration: MotionDurationTabEnter,
			Ease:     motionEaseOutQuint(),
			Oklab:    true,
		},
	}
}

// transitionComposerActionSecondary animates secondary composer actions
// (auxiliary Stop circle / Queue pill) entering or leaving beside the primary CTA.
func transitionComposerActionSecondary() motionTransition {
	return motionTransition{
		Colors:       true,
		Opacity:      true,
		Pose:         true,
		Animation:    ui.Animation{Duration: MotionDurationFast, Ease: motionEaseOutQuint(), Oklab: true},
		ExitDuration: MotionDurationExitFast,
		ExitEase:     motionEaseOutQuart(),
		Enter:        fadePose(0, 0.92),
		Exit:         fadePose(0, 0.92),
	}
}

// transitionComposerGlyph crossfades the inner icon/glyph inside the primary
// composer action circle (Send arrow <-> Stop square).
func transitionComposerGlyph() motionTransition {
	return motionTransition{
		Colors:       true,
		Opacity:      true,
		Pose:         true,
		Animation:    ui.Animation{Duration: MotionDurationMicro, Ease: motionEaseOutQuart(), Oklab: true},
		ExitDuration: MotionDurationExitFast,
		ExitEase:     motionEaseOutQuart(),
		Enter:        fadePose(0, 0.85),
		Exit:         fadePose(0, 0.85),
	}
}

// contentTransitionText crossfades dynamic short text badges (e.g. Vim mode
// pill, active workspace context label).
func contentTransitionText() ui.ContentTransition {
	return ui.ContentTransition{
		Animation: ui.Animation{
			Duration: MotionDurationContent,
			Ease:     motionEaseOutQuint(),
		},
	}
}

// contentTransitionNumeric rolls changing counter digits smoothly (e.g. diff
// hunk counter, Needs-You count, pairing countdown).
func contentTransitionNumeric() ui.ContentTransition {
	return ui.ContentTransition{
		Numeric: true,
		Animation: ui.Animation{
			Duration: MotionDurationContent,
			Ease:     motionEaseOutQuint(),
		},
	}
}

// renderDisclosureChevron paints a crisp vector disclosure chevron that rotates
// cleanly from 0° (collapsed) to 90° (expanded) under normal motion and snaps
// immediately under OS ReduceMotion.
func (app *App) renderDisclosureChevron(expandedFn func() bool) ui.Element {
	box := ui.Box().
		AccessHidden(true).
		Style(
			s.Width(12),
			s.Height(12),
			s.NoShrink(true),
			s.Align(s.Center),
			s.Justify(s.Center),
			transitionCardInteractive().attr(),
			s.When(expandedFn, s.Rotate(90)),
		)
	col := s.Palette.TextMuted
	strokeW := GlyphStrokeDark
	ui.Effect(func() {
		app.themeRev.Get()
		spec := app.currentTheme()
		nextCol := s.Palette.TextMuted
		if spec.UI != nil && spec.UI.TextMuted.IsSet() {
			nextCol = spec.UI.TextMuted
		}
		nextStroke := GlyphStrokeWeight(spec.Dark)
		if nextCol != col || nextStroke != strokeW {
			col = nextCol
			strokeW = nextStroke
			box.Repaint()
		}
	})
	box.Draw(func(p *ui.Painter, r ui.Rect) {
		drawDisclosureChevron(p, r, col, strokeW)
	})
	return box
}

func drawDisclosureChevron(p *ui.Painter, r ui.Rect, col s.Color, strokeW float32) {
	if r.W < 4 || r.H < 4 {
		return
	}
	col = resolvePainterColor(p, col)
	cx := r.X + r.W*0.5
	cy := r.Y + r.H*0.5
	var path ui.Path
	path.MoveTo(cx-1.8, cy-3.2).LineTo(cx+1.8, cy).LineTo(cx-1.8, cy+3.2)
	p.StrokePath(&path, max(float32(1.0), strokeW*0.95), col)
}

func drawCollapseUpChevron(p *ui.Painter, r ui.Rect, col s.Color, strokeW float32) {
	if r.W < 4 || r.H < 4 {
		return
	}
	col = resolvePainterColor(p, col)
	cx := r.X + r.W*0.5
	cy := r.Y + r.H*0.5
	var path ui.Path
	path.MoveTo(cx-3.2, cy+1.6).LineTo(cx, cy-1.8).LineTo(cx+3.2, cy+1.6)
	p.StrokePath(&path, max(float32(1.0), strokeW*0.95), col)
}

// renderInlineCollapseButton renders a quiet borderless inline "⌃ Collapse / 收起"
// text button suitable for right-aligned placement inside an existing footer row.
func (app *App) renderInlineCollapseButton(key string, onCollapse func()) {
	labelFn := func() string {
		app.themeRev.Get()
		return app.msgs().CommonCollapse()
	}
	btn := ui.ButtonBase().Key(key).
		Role(ui.RoleButton).
		Group().
		Label(labelFn).
		KeepFocus().
		TabStop(false).
		Style(
			s.NoShrink(true),
			s.Height(22),
			s.Padding(0, SpaceTight),
			s.Gap(Space1),
			s.Align(s.Center),
			s.Justify(s.Center),
			s.Radius(RadiusSM),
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
		if onCollapse != nil {
			onCollapse()
		}
	})
	btn.Children(func() {
		chev := ui.Box().
			AccessHidden(true).
			Style(s.Width(12), s.Height(12), s.NoShrink(true))
		col := s.Palette.TextMuted
		strokeW := GlyphStrokeDark
		ui.Effect(func() {
			app.themeRev.Get()
			spec := app.currentTheme()
			nextCol := s.Palette.TextMuted
			if spec.UI != nil && spec.UI.TextMuted.IsSet() {
				nextCol = spec.UI.TextMuted
			}
			nextStroke := GlyphStrokeWeight(spec.Dark)
			if nextCol != col || nextStroke != strokeW {
				col = nextCol
				strokeW = nextStroke
				chev.Repaint()
			}
		})
		chev.Draw(func(p *ui.Painter, r ui.Rect) {
			drawCollapseUpChevron(p, r, col, strokeW)
		})
		ui.Text(labelFn).
			Style(
				s.Font(platformChatFont()),
				s.FontSize(chatBadgeFontSize),
				s.FontWeight(s.Medium),
				s.SingleLine(true),
				s.TextColor(s.Palette.TextMuted),
				s.GroupHover(s.TextColor(s.Palette.Text)),
				s.GroupPressed(s.TextColor(s.Palette.Text)),
			)
	})
}

// renderExpandedCardCollapseFooter renders a quiet borderless bottom-of-card
// "Collapse / 收起" text button strip so users can fold long expanded cards
// directly from the bottom without scrolling back to the top header.
func (app *App) renderExpandedCardCollapseFooter(
	key string,
	showTopDivider bool,
	onCollapse func(),
) {
	labelFn := func() string {
		app.themeRev.Get()
		return app.msgs().CommonCollapse()
	}

	wrapperAttrs := []s.Attr{
		s.Width(s.Fill),
		s.Align(s.Center),
		s.Justify(s.Center),
	}
	if showTopDivider {
		wrapperAttrs = append(wrapperAttrs,
			s.Margin(SpaceHair, 0, 0, 0),
			s.Dynamic(func() s.Attr {
				app.themeRev.Get()
				return s.Of(
					s.BorderWidth(1, 0, 0, 0),
					s.BorderColor(app.currentTheme().Tokens.HairlineBorder),
				)
			}),
		)
	}

	ui.Row().Key(key + "-wrap").
		Style(wrapperAttrs...).
		Children(func() {
			btn := ui.ButtonBase().Key(key).
				Role(ui.RoleButton).
				Group().
				Label(labelFn).
				KeepFocus().
				TabStop(false).
				Style(
					s.Width(s.Fill),
					s.Height(22),
					s.Padding(0, Space2),
					s.Gap(Space1),
					s.Align(s.Center),
					s.Justify(s.Center),
					s.Radius(RadiusSM),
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
				if onCollapse != nil {
					onCollapse()
				}
			})
			btn.Children(func() {
				chev := ui.Box().
					AccessHidden(true).
					Style(s.Width(12), s.Height(12), s.NoShrink(true))
				col := s.Palette.TextMuted
				strokeW := GlyphStrokeDark
				ui.Effect(func() {
					app.themeRev.Get()
					spec := app.currentTheme()
					nextCol := s.Palette.TextMuted
					if spec.UI != nil && spec.UI.TextMuted.IsSet() {
						nextCol = spec.UI.TextMuted
					}
					nextStroke := GlyphStrokeWeight(spec.Dark)
					if nextCol != col || nextStroke != strokeW {
						col = nextCol
						strokeW = nextStroke
						chev.Repaint()
					}
				})
				chev.Draw(func(p *ui.Painter, r ui.Rect) {
					drawCollapseUpChevron(p, r, col, strokeW)
				})
				ui.Text(labelFn).
					Style(
						s.Font(platformChatFont()),
						s.FontSize(chatBadgeFontSize),
						s.FontWeight(s.Medium),
						s.SingleLine(true),
						s.TextColor(s.Palette.TextMuted),
						s.GroupHover(s.TextColor(s.Palette.Text)),
						s.GroupPressed(s.TextColor(s.Palette.Text)),
					)
			})
		})
}

// shuttleSweepAnimation returns the restrained 340ms exponential-out
// animation for Selvedge & Shuttle vector micro-motion settles.
func shuttleSweepAnimation() ui.Animation {
	return ui.Animation{
		Duration: MotionDurationShuttleSweep,
		Ease:     motionEaseOutExpo(),
	}
}

// bindShuttleMountSweep runs a finite 0->1 shuttle sweep when an element mounts
// (e.g., Collaboration Ledger handoff bridge or Peer Route bridge), settling idle
// after MotionDurationShuttleSweep (340ms) and jumping immediately to 1 under OS
// ReduceMotion, Instant, or disabled motion.
func (app *App) bindShuttleMountSweep(c *ui.Context, el ui.Element, progressOut *float32) {
	if c == nil || !app.motionEnabled || c.Instant() || ui.Untrack(func() bool { return c.Preferences().ReduceMotion }) {
		*progressOut = 1
		return
	}
	anim := ui.NewAnimated(0, shuttleSweepAnimation())
	*progressOut = 0
	ui.Effect(func() {
		v := anim.Get()
		if v != *progressOut {
			*progressOut = v
			el.Repaint()
		}
	})
	alive := true
	ui.OnCleanup(func() { alive = false })
	c.Post(func() {
		if alive {
			anim.Set(1)
		}
	})
}

// bindShuttleTransitionSweep runs a single finite 0->1 shuttle settle sweep
// whenever activeFn transitions from active (true) to settled (false). Already-
// settled historical items start at 1.0 with zero animation spin.
func (app *App) bindShuttleTransitionSweep(c *ui.Context, el ui.Element, activeFn func() bool, progressOut *float32) {
	*progressOut = 1
	if c == nil || !app.motionEnabled || c.Instant() {
		return
	}
	anim := ui.NewAnimated(1, shuttleSweepAnimation())
	ui.Effect(func() {
		v := anim.Get()
		if v != *progressOut {
			*progressOut = v
			el.Repaint()
		}
	})
	ui.Watch(activeFn, func(curActive, prevActive bool) {
		if prevActive && !curActive {
			if c.Preferences().ReduceMotion || c.Instant() || !app.motionEnabled {
				anim.Jump(1)
				return
			}
			anim.Jump(0)
			anim.Set(1)
		}
	})
}
