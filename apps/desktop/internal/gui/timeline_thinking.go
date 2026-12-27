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
	assistantMetaRowH = float32(22)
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
	if msg == nil {
		return ""
	}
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
	if msg == nil {
		return metaNoThought
	}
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

func (app *App) ensureThoughtMdOpts() *markdown.Options {
	if app.thoughtMdOpts.Reveal == nil ||
		app.thoughtMdOpts.Theme == nil ||
		app.thoughtMdOpts.OnLink == nil ||
		app.thoughtMdOpts.CodeLink == nil ||
		app.thoughtMdOpts.LinkMenu == nil ||
		app.thoughtMdOpts.Preview == nil {
		app.configureMarkdownOptions()
	}
	return &app.thoughtMdOpts
}

// renderAssistantHarnessAndThought renders the fixed 22px meta row that heads
// every assistant reply plus, when expanded, the verbatim thinking body.
func (app *App) renderAssistantHarnessAndThought(_ ThemeSpec, threadID string, msgID int, msgIdxFn func() int) {
	c := ui.Current()
	resolve := func() (*threadItem, *timelineMessage) {
		return app.resolveTimelineMessage(threadID, msgID, msgIdxFn)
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
		streaming       bool
		hasStart        bool
		startedUnixNano int64
		tick            uint64
	}
	ui.Watch(func() thoughtTimerKey {
		app.timelineRev.Get()
		_, curMsg := resolve()
		if curMsg == nil {
			return thoughtTimerKey{tick: elapsedTick.Get()}
		}
		var startedNano int64
		hasStart := !curMsg.ThoughtStartedAt.IsZero()
		if hasStart {
			startedNano = curMsg.ThoughtStartedAt.UnixNano()
		}
		return thoughtTimerKey{
			streaming:       curMsg.ThoughtStreaming,
			hasStart:        hasStart,
			startedUnixNano: startedNano,
			tick:            elapsedTick.Get(),
		}
	}, func(cur, _ thoughtTimerKey) {
		if !cur.streaming || !cur.hasStart {
			return
		}
		now := c.Now()
		if now.IsZero() {
			return
		}
		_, curMsg := resolve()
		if curMsg == nil || curMsg.ThoughtStartedAt.IsZero() {
			return
		}
		interval := 100 * time.Millisecond
		if now.Sub(curMsg.ThoughtStartedAt) >= 10*time.Second {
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
		curTh, curMsg := resolve()
		st := assistantMetaStateFor(curMsg)
		isLatest := curTh != nil && curMsg != nil && len(curTh.Messages) > 0 && curTh.Messages[len(curTh.Messages)-1] != nil && curTh.Messages[len(curTh.Messages)-1].ID == curMsg.ID
		tk := threadID
		if curTh != nil {
			tk = curTh.ID
		}
		hasText := curMsg != nil && curMsg.ThoughtText != ""
		lbl := ""
		if st == metaStreaming && !hasText {
			lbl = app.formatThoughtHeaderLabel(c.Now(), curMsg)
		}
		return metaFadeKey{
			state:     st,
			hasText:   hasText,
			isLatest:  isLatest,
			animate:   app.shouldAnimateThinkingIn(c),
			threadKey: tk,
			label:     lbl,
		}
	}, func(cur, _ metaFadeKey) {
		if !cur.isLatest {
			fadeLabelSig.Set("")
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
		curTh, curMsg := resolve()
		var hk protocol.HarnessKind
		if curMsg != nil {
			hk = curMsg.Harness
		}
		if hk == "" && curTh != nil {
			hk = curTh.Harness
		}
		_, name := harnessMarkAndShortName(hk)
		return hk, name
	}

	labelTextFn := func() string {
		app.timelineRev.Get()
		app.themeRev.Get()
		elapsedTick.Get()
		_, curMsg := resolve()
		return app.formatThoughtHeaderLabel(c.Now(), curMsg)
	}

	metaRow := ui.Row().Key(fmt.Sprintf("asst-meta-%d", msgID)).
		Style(s.Width(s.Fill), s.MinWidth(0), s.MinHeight(assistantMetaRowH), s.Align(s.Center), s.Gap(Space1), s.Wrap(true))

	coupledAbove := false
	landingBeadCol := s.Transparent
	ui.Effect(func() {
		app.timelineRev.Get()
		app.themeRev.Get()
		curTh, curMsg := resolve()
		idx := resolveMessageIndex(curTh, curMsg, msgIdxFn())
		coupling := peerCouplingFor(curTh, idx-1)
		nextCoupled := coupling.Coupled
		nextBeadCol := s.Transparent
		if nextCoupled && curTh != nil && idx-1 >= 0 && idx-1 < len(curTh.Messages) && curTh.Messages[idx-1] != nil && curTh.Messages[idx-1].PeerCard != nil {
			spec := app.currentTheme()
			_, kindFg, _, _ := app.peerKindBadge(spec, curTh.Messages[idx-1].PeerCard.Kind)
			nextBeadCol = PeerRelayStitchColor(spec, kindFg)
		}
		if nextCoupled != coupledAbove || nextBeadCol != landingBeadCol {
			coupledAbove = nextCoupled
			landingBeadCol = nextBeadCol
			metaRow.Repaint()
		}
	})
	metaRow.Draw(func(p *ui.Painter, r ui.Rect) {
		if !coupledAbove || landingBeadCol.A == 0 || r.W < peerShuttleCX+2 || r.H < 4 {
			return
		}
		p.Fill(
			ui.Rect{X: r.X + peerShuttleCX - 1.1, Y: r.Y + 0.4, W: 2.2, H: 2.2},
			resolvePainterColor(p, landingBeadCol),
			1.1,
		)
	})

	metaRow.Children(func() {
			// 1. Shared 14px slot: live loader while thinking/running tools/streaming, colored harness brand logo otherwise.
			type metaSlotKey struct {
				mode         int // 0=brand, 1=thinking, 2=activity, 3=streaming
				loaderKind   activityLoaderKind
				harness      protocol.HarnessKind
				themeRev     uint64
				animate      bool
				reduceMotion bool
			}
			ui.Box().Key(fmt.Sprintf("asst-meta-slot-%d", msgID)).
				Style(s.Width(assistantMetaSlot), s.Height(assistantMetaSlot), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center)).
				Children(func() {
					ui.DynamicOn(func() metaSlotKey {
						app.timelineRev.Get()
						tRev := app.themeRev.Get()
						_, curMsg := resolve()
						hk, _ := resolveHarness()
						anim := app.shouldAnimateThinkingIn(c)
						rm := c.Preferences().ReduceMotion
						st := assistantMetaStateFor(curMsg)
						if st == metaStreaming {
							return metaSlotKey{mode: 1, harness: hk, themeRev: tRev, animate: anim, reduceMotion: rm}
						}
						if sum := resolveMessageActivity(curMsg); sum.ActiveCount > 0 {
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
						if curMsg != nil && !curMsg.Done {
							if strings.TrimSpace(curMsg.Content) != "" {
								return metaSlotKey{mode: 3, harness: hk, themeRev: tRev, animate: anim, reduceMotion: rm}
							}
							return metaSlotKey{mode: 1, harness: hk, themeRev: tRev, animate: anim, reduceMotion: rm}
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
							ui.Box().Key(fmt.Sprintf("asst-meta-thinking-loader-%d", msgID)).
								Style(s.Width(assistantMetaSlot), s.Height(assistantMetaSlot)).
								Draw(func(p *ui.Painter, r ui.Rect) {
									_, curMsg := resolve()
									slow := curMsg != nil && curMsg.ThoughtStreaming && !curMsg.ThoughtStartedAt.IsZero() && !p.Now().IsZero() && p.Now().Sub(curMsg.ThoughtStartedAt) > thinkingLoaderSlowAfter
									drawThinkingWeaveLoader(p, r, accent, muted, strokeW, k.animate, k.reduceMotion, slow)
								})
						case 2:
							loaderAccent := activityLoaderAccentColor(spec, k.loaderKind)
							muted := spec.UI.TextMuted
							strokeW := GlyphStrokeWeight(spec.Dark)
							ui.Box().Style(s.Width(assistantMetaSlot), s.Height(assistantMetaSlot)).
								Draw(func(p *ui.Painter, r ui.Rect) {
									var startedAt time.Time
									if _, curMsg := resolve(); curMsg != nil {
										if sum := resolveMessageActivity(curMsg); sum.ActiveCount > 0 {
											if domItem, ok := dominantActiveActivityItem(sum); ok {
												startedAt = domItem.StartedAt
											}
										}
									}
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
			}).Key(fmt.Sprintf("asst-harness-%d", msgID)).
				Style(s.Font(platformChatFont()), s.FontSize(chatRowFontSize), s.SingleLine(true), s.NoShrink(true), s.TextColor(s.Palette.TextMuted))

			// 3. Thinking fragment.
			type metaFragKey struct {
				state     assistantMetaState
				canToggle bool
			}
			ui.DynamicOn(func() metaFragKey {
				app.timelineRev.Get()
				_, curMsg := resolve()
				st := assistantMetaStateFor(curMsg)
				return metaFragKey{
					state:     st,
					canToggle: st == metaStreaming || st == metaThoughtDone,
				}
			}, func(k metaFragKey) {
				if k.state == metaNoThought {
					ui.Show(func() bool { return fadeLabelSig.Get() != "" }, func() {
						ui.Row().Key(fmt.Sprintf("asst-meta-fade-%d", msgID)).
							Style(s.Gap(Space1), s.Align(s.Center), ui.LiveOpacity(fadeOpacity)).
							Children(func() {
								ui.Text("·").Style(s.Font(platformChatFont()), s.FontSize(chatRowFontSize), s.SingleLine(true), s.TextColor(s.Palette.TextMuted))
								ui.Text(func() string { return fadeLabelSig.Get() + " ›" }).
									Style(s.Font(platformChatFont()), s.FontSize(chatRowFontSize), s.FontFeatures("tnum"), s.SingleLine(true), s.TextColor(s.Palette.TextMuted))
							})
					})
					return
				}

				ui.Text("·").Style(s.Font(platformChatFont()), s.FontSize(chatRowFontSize), s.SingleLine(true), s.NoShrink(true), s.TextColor(s.Palette.TextMuted))
				labelCol := s.Palette.TextMuted
				if k.state == metaStreaming {
					labelCol = s.Palette.Text
				}
				if !k.canToggle {
					ui.Text(labelTextFn).
						Style(s.Font(platformChatFont()), s.FontSize(chatRowFontSize), s.FontFeatures("tnum"), s.SingleLine(true), s.MinWidth(0), s.TextColor(labelCol)).
						TruncateMiddle()
					return
				}

				// Click target is the label + SpaceTight padding only (never the full row);
				// the negative margin keeps the text optically glued to the separator.
				btn := ui.Row().Key(fmt.Sprintf("thought-row-%d", msgID)).
					Role(ui.RoleButton).
					Expanded(func() bool {
						app.timelineRev.Get()
						_, curMsg := resolve()
						return curMsg != nil && curMsg.ThoughtOpen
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
					_, curMsg := resolve()
					if curMsg == nil {
						return
					}
					curMsg.ThoughtOpen = !curMsg.ThoughtOpen
					if curMsg.MsgKey != "" {
						if app.thoughtExpanded == nil {
							app.thoughtExpanded = make(map[string]bool)
						}
						app.thoughtExpanded[curMsg.MsgKey] = curMsg.ThoughtOpen
					}
					app.notifyTimeline()
				})
				btn.Children(func() {
					ui.Text(labelTextFn).
						Style(s.Font(platformChatFont()), s.FontSize(chatRowFontSize), s.FontFeatures("tnum"), s.SingleLine(true), s.MinWidth(0), s.TextColor(labelCol)).
						TruncateMiddle()
					app.renderDisclosureChevron(func() bool {
						app.timelineRev.Get()
						_, curMsg := resolve()
						return curMsg != nil && curMsg.ThoughtOpen
					})
				})
			})

			// 4. Peer-triggered reply provenance pill (when turn was initiated by a peer message).
			type peerTriggerPillKey struct {
				show      bool
				harness   protocol.HarnessKind
				branch    string
				title     string
				sessionID string
				themeRev  uint64
			}
			ui.DynamicOn(func() peerTriggerPillKey {
				app.timelineRev.Get()
				tRev := app.themeRev.Get()
				_, curMsg := resolve()
				if curMsg == nil || curMsg.PeerTrigger == nil || curMsg.PeerTrigger.OverlapNotice {
					return peerTriggerPillKey{themeRev: tRev}
				}
				trig := curMsg.PeerTrigger
				return peerTriggerPillKey{
					show:      true,
					harness:   trig.FromHarness,
					branch:    strings.TrimSpace(trig.FromBranch),
					title:     strings.TrimSpace(trig.FromTitle),
					sessionID: strings.TrimSpace(trig.FromSessionID),
					themeRev:  tRev,
				}
			}, func(k peerTriggerPillKey) {
				if !k.show {
					return
				}
				spec := app.currentTheme()
				m := app.msgs()
				sourceTag := formatPeerParticipantTag(k.harness, k.branch, k.title, k.sessionID, m.PeerSenderFallback())
				pillText := "↩ " + m.PeerTurnRespondingTo(sourceTag)
				tip := k.title
				if tip == "" {
					tip = sourceTag
				}
				col := spec.Tokens.StatusPlan
				ui.Text(pillText).
					Key(fmt.Sprintf("asst-peer-trigger-%d", msgID)).
					Style(
						s.FontSize(chatBadgeFontSize),
						s.FontWeight(s.Bold),
						s.SingleLine(true),
						s.NoShrink(true),
						s.MaxWidth(260),
						s.Padding(1, SpaceTight),
						s.Radius(RadiusSM),
						s.TextColor(col),
						s.Background(col.Alpha(0.14)),
						s.BorderWidth(1),
						s.BorderColor(col.Alpha(0.35)),
					).
					TruncateMiddle().
					Tooltip(tip)
			})
		})

	type thoughtBodyKey struct {
		open     bool
		themeRev uint64
	}
	ui.DynamicOn(func() thoughtBodyKey {
		app.timelineRev.Get()
		_, curMsg := resolve()
		st := assistantMetaStateFor(curMsg)
		canToggle := st == metaStreaming || st == metaThoughtDone
		return thoughtBodyKey{
			open:     curMsg != nil && curMsg.ThoughtOpen && canToggle,
			themeRev: app.themeRev.Get(),
		}
	}, func(k thoughtBodyKey) {
		if !k.open {
			return
		}
		app.renderExpandedThoughtBody(app.currentTheme(), threadID, msgID, msgIdxFn)
	})
}

// renderExpandedThoughtBody shows the verbatim reasoning with a static 1px
// hairline rail. No streaming border box, no shimmer, no skeleton.
func (app *App) renderExpandedThoughtBody(spec ThemeSpec, threadID string, msgID int, msgIdxFn func() int) {
	c := ui.Current()
	t := spec.UI
	if t == nil {
		t = c.Theme()
	}
	opts := app.ensureThoughtMdOpts()
	syncThoughtMarkdownTheme(opts.Theme, t, spec)

	resolve := func() (*threadItem, *timelineMessage) {
		return app.resolveTimelineMessage(threadID, msgID, msgIdxFn)
	}

	bodyCol := ui.Column().Key(fmt.Sprintf("thought-body-%d", msgID)).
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
			_, curMsg := resolve()
			return curMsg != nil && curMsg.ThoughtText != ""
		}, func() {
			markdown.Stream(
				func() string {
					app.timelineRev.Get()
					_, curMsg := resolve()
					if curMsg == nil {
						return ""
					}
					return preprocessMarkdownForDisplay(curMsg.ThoughtText)
				},
				func() bool {
					app.timelineRev.Get()
					_, curMsg := resolve()
					if curMsg == nil {
						return true
					}
					return !curMsg.ThoughtStreaming || !app.shouldAnimateThinkingIn(c)
				},
				opts,
			)
		}, func() {
			ui.Text(func() string {
				app.themeRev.Get()
				return app.msgs().TimelineThinkingWaiting()
			}).Style(s.Font(platformChatFont()), s.FontSize(chatRowFontSize), s.TextColor(s.Palette.TextMuted))
		})

		app.renderExpandedCardCollapseFooter(fmt.Sprintf("btn-thought-collapse-%d", msgID), true, func() {
			_, curMsg := resolve()
			if curMsg == nil || !curMsg.ThoughtOpen {
				return
			}
			curMsg.ThoughtOpen = false
			if curMsg.MsgKey != "" {
				if app.thoughtExpanded == nil {
					app.thoughtExpanded = make(map[string]bool)
				}
				app.thoughtExpanded[curMsg.MsgKey] = false
			}
			app.notifyTimeline()
		})
	})
}

func syncThoughtMarkdownTheme(dst *markdown.Theme, t *ui.Theme, spec ThemeSpec) {
	if dst == nil || t == nil {
		return
	}
	if spec.UI == nil {
		spec.UI = t
	}
	transparent := spec.Transparent
	if !transparent.IsSet() {
		transparent = s.Transparent
	}
	hairline := markdownHairline(spec)
	thoughtCodeInk, thoughtCodeBg := markdownThoughtInlineCodeStyle(spec)
	thoughtQuoteBar := t.Accent.Alpha(0.35)
	if spec.Dark {
		thoughtQuoteBar = t.Accent.Alpha(0.40)
	}

	dst.FontSize = chatThoughtFontSize
	dst.Font = platformChatFont()
	dst.CodeFont = platformCodeFont()
	dst.LineHeight = chatThoughtLineHeight
	dst.CodeLineHeight = chatThoughtCodeLineHeight
	dst.Text = t.TextMuted
	dst.Muted = t.TextMuted
	dst.Strong = t.Text
	dst.StrongWeight = s.Semibold
	dst.Link = t.Accent
	dst.LinkWeight = s.Medium
	dst.Code = thoughtCodeInk
	dst.CodeBackground = thoughtCodeBg
	dst.CodeSize = chatThoughtCodeSizeRatio
	dst.InlineCodeSize = chatThoughtCodeSizeRatio
	dst.CodeBlockBackground = markdownCodeBlockSurface(spec)
	dst.CodeBlockBorder = markdownCodeBlockBorderColor(spec)
	dst.CodeBlockRadius = RadiusLG
	dst.CodeBlockPadding = 12.0 / 14.0
	dst.CodeColors = markdownCodeSyntaxColors(spec)
	dst.Headings = [6]markdown.HeadingStyle{
		{Size: 17.0 / 14.0, Weight: s.Semibold, Color: t.TextMuted, Top: 16.0 / 14.0, Bottom: 5.0 / 14.0, Rule: false},
		{Size: 16.0 / 14.0, Weight: s.Semibold, Color: t.TextMuted, Top: 14.0 / 14.0, Bottom: 5.0 / 14.0, Rule: false},
		{Size: 15.0 / 14.0, Weight: s.Semibold, Color: t.TextMuted, Top: 12.0 / 14.0, Bottom: 4.0 / 14.0, Rule: false},
		{Size: 1.0, Weight: s.Semibold, Color: t.TextMuted, Top: 12.0 / 14.0, Bottom: 4.0 / 14.0, Rule: false},
		{Size: 1.0, Weight: s.Semibold, Color: t.TextMuted, Top: 12.0 / 14.0, Bottom: 4.0 / 14.0, Rule: false},
		{Size: 1.0, Weight: s.Semibold, Color: t.TextMuted, Top: 12.0 / 14.0, Bottom: 4.0 / 14.0, Rule: false},
	}
	dst.QuoteBar = thoughtQuoteBar
	dst.QuoteBarWidth = 2
	dst.QuoteText = t.TextMuted
	for idx := range dst.Alerts {
		ink, _, _, _ := markdownAlertColors(spec, idx)
		dst.Alerts[idx] = ink
	}
	dst.Rule = markdownRuleColor(spec)
	dst.BlockSpacing = 8.0 / 14.0
	dst.ItemSpacing = 4.0 / 14.0
	dst.ListIndent = 20.0 / 14.0
	dst.TableBorder = hairline
	dst.TableHeader = transparent
	dst.TableStripe = transparent
	dst.TableCellPadding = [2]float32{10.0 / 14.0, 6.0 / 14.0}
	dst.TableMaxColumn = 24
	dst.Mark = spec.BadgeWarning.Alpha(0.24)
	dst.Checkbox = t.Accent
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
