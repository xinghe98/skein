package gui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestEnsureContrastPreservesPassingAndHardensLowContrast(t *testing.T) {
	bgDark := style.Hex("#141519")
	bgLight := style.Hex("#ffffff")

	// 1. Already-passing color is returned unchanged.
	high := style.Hex("#e2e8f0").Alpha(0.85)
	if got := EnsureContrast(high, bgDark, 3.0); got != high {
		t.Fatalf("EnsureContrast modified passing color: got %+v, want %+v", got, high)
	}

	// 2. Translucent color below min steps alpha upward until >= min.
	faint := style.Hex("#e2e8f0").Alpha(0.18)
	if ContrastRatio(faint, bgDark) >= 3.0 {
		t.Fatalf("test setup error: expected faint contrast < 3.0, got %.2f", ContrastRatio(faint, bgDark))
	}
	lifted := EnsureContrast(faint, bgDark, 3.0)
	if r := ContrastRatio(lifted, bgDark); r < 3.0 {
		t.Fatalf("EnsureContrast alpha lift failed: %.2f:1 < 3.0:1", r)
	}
	if lifted.A <= faint.A {
		t.Fatalf("expected lifted alpha > %d, got %d", faint.A, lifted.A)
	}
	// Hue RGB channels stay preserved when alpha lift alone suffices.
	if lifted.R != faint.R || lifted.G != faint.G || lifted.B != faint.B {
		t.Fatalf("expected alpha lift to preserve RGB (%d,%d,%d), got (%d,%d,%d)",
			faint.R, faint.G, faint.B, lifted.R, lifted.G, lifted.B)
	}

	// 3. Opaque low-contrast color hardens in Oklab toward ContrastInk(bg).
	lowOpaqueDark := style.Hex("#262830")
	hardenedDark := EnsureContrast(lowOpaqueDark, bgDark, 3.0)
	if r := ContrastRatio(hardenedDark, bgDark); r < 3.0 {
		t.Fatalf("EnsureContrast Oklab dark harden failed: %.2f:1 < 3.0:1", r)
	}
	lowOpaqueLight := style.Hex("#d4d8df")
	hardenedLight := EnsureContrast(lowOpaqueLight, bgLight, 3.0)
	if r := ContrastRatio(hardenedLight, bgLight); r < 3.0 {
		t.Fatalf("EnsureContrast Oklab light harden failed: %.2f:1 < 3.0:1", r)
	}

	// 4. Deterministic across repeated calls.
	if got2 := EnsureContrast(lowOpaqueLight, bgLight, 3.0); got2 != hardenedLight {
		t.Fatalf("EnsureContrast not deterministic: %+v != %+v", got2, hardenedLight)
	}
}

func TestPeerRelayStitchColorMeetsSC1411AcrossBuiltinsAndCustomStress(t *testing.T) {
	for _, spec := range BuiltinThemes() {
		kindHues := []struct {
			name string
			col  style.Color
		}{
			{"question", spec.Tokens.StatusWorking},
			{"answer", spec.Tokens.StatusDone},
			{"alert", spec.Tokens.StatusApproval},
			{"info", spec.Tokens.StatusPlan},
			{"claim", spec.UI.TextMuted},
		}
		for _, kh := range kindHues {
			stitch := PeerRelayStitchColor(spec, kh.col)
			if r := ContrastRatio(stitch, spec.UI.Background); r < 3.0 {
				t.Errorf("theme %q kind %s PeerRelayStitchColor/Background = %.2f:1 < 3.0:1", spec.Name, kh.name, r)
			}
		}
	}

	// Low-contrast custom theme stress case: near-background kind hue + muted text
	// must still be lifted by EnsureContrast to >= 3.0:1.
	stressUI := *ui.DarkTheme()
	stressUI.Background = style.Hex("#2e3440")
	stressUI.TextMuted = style.Hex("#434c5e")
	stressSpec := ThemeSpec{Name: "LowContrastStress", Dark: true, UI: &stressUI}
	stitch := PeerRelayStitchColor(stressSpec, style.Hex("#3b4252"))
	if r := ContrastRatio(stitch, stressUI.Background); r < 3.0 {
		t.Fatalf("custom stress theme PeerRelayStitchColor = %.2f:1 < 3.0:1", r)
	}
}

func TestPeerSelvedgeStateForMarksCouplingAndHopKnots(t *testing.T) {
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()

	spec := app.currentTheme()
	started := time.Date(2026, 12, 12, 14, 0, 0, 0, time.UTC)

	peerMsg := &timelineMessage{
		ID:     101,
		MsgKey: "peer-m1",
		Role:   protocol.RoleSystem,
		PeerCard: &timelinePeerCard{
			MessageID: "m1",
			Direction: client.PeerDirectionIncoming,
			Kind:      protocol.PeerMsgQuestion,
			WokeTurn:  true,
			HopDepth:  4,
			CreatedAt: started,
		},
		Done: true,
	}
	asstMsg := &timelineMessage{
		ID:               102,
		MsgKey:           "asst-1",
		Role:             protocol.RoleAssistant,
		ThoughtStartedAt: started.Add(time.Second),
		PeerTrigger: &client.PeerTurnTrigger{
			MessageID: "m1",
			Kind:      protocol.PeerMsgQuestion,
		},
		Done: false,
	}
	th := &threadItem{
		ID:       "sess-beta",
		Messages: []*timelineMessage{peerMsg, asstMsg},
	}

	// 1. Live coupled woke arrive card with hop clamping (HopDepth=4 -> 2 beads).
	st := app.peerSelvedgeStateFor(th, peerMsg, peerMsg.PeerCard, 0, false)
	if st.mark != client.PeerMarkArrive {
		t.Fatalf("mark = %q, want %q", st.mark, client.PeerMarkArrive)
	}
	if !st.coupled || !st.relayLive {
		t.Fatalf("expected coupled=true relayLive=true, got %+v", st)
	}
	if st.hopKnots != 2 {
		t.Fatalf("hopKnots = %d, want 2 (clamped)", st.hopKnots)
	}
	if wantSW := GlyphStrokeWeight(spec.Dark) * 0.9; st.strokeW != wantSW {
		t.Fatalf("strokeW = %v, want %v", st.strokeW, wantSW)
	}

	// 2. Settled assistant turn turns relayLive false while keeping coupled true.
	asstMsg.Done = true
	stSettled := app.peerSelvedgeStateFor(th, peerMsg, peerMsg.PeerCard, 0, true)
	if !stSettled.coupled || stSettled.relayLive || !stSettled.expanded {
		t.Fatalf("expected settled coupled expanded state, got %+v", stSettled)
	}

	// 3. Mismatched trigger ID breaks coupling.
	asstMsg.PeerTrigger.MessageID = "other-id"
	if c := peerCouplingFor(th, 0); c.Coupled || c.Live {
		t.Fatalf("expected ID mismatch to disable coupling, got %+v", c)
	}

	// 4. Steered alert maps to PeerMarkSnag; incoming/outgoing use directional gutter inks and geometry.
	snagPC := &timelinePeerCard{Direction: client.PeerDirectionIncoming, Kind: protocol.PeerMsgAlert, SteeredTurn: true}
	if got := app.peerSelvedgeStateFor(nil, nil, snagPC, -1, false).mark; got != client.PeerMarkSnag {
		t.Fatalf("steered alert mark = %q, want %q", got, client.PeerMarkSnag)
	}
	outPC := &timelinePeerCard{Direction: client.PeerDirectionOutgoing, Kind: protocol.PeerMsgQuestion}
	inPC := &timelinePeerCard{Direction: client.PeerDirectionIncoming, Kind: protocol.PeerMsgQuestion}
	stOut := app.peerSelvedgeStateFor(nil, nil, outPC, -1, false)
	stIn := app.peerSelvedgeStateFor(nil, nil, inPC, -1, false)
	if stOut.mark != client.PeerMarkDepart {
		t.Fatalf("outgoing mark = %q, want %q", stOut.mark, client.PeerMarkDepart)
	}
	if !stOut.isOutgoing || stOut.isBroadcast || stIn.isOutgoing || stIn.isBroadcast {
		t.Fatalf("unexpected direction flags out=%+v in=%+v", stOut, stIn)
	}
	bg := peerTimelineBackground(spec)
	wantOutInk := EnsureContrast(peerTimelineTextMuted(spec), bg, 3.0)
	wantInInk := EnsureContrast(spec.Tokens.StatusWorking, bg, 3.0)
	if stOut.thread != wantOutInk || stOut.ring != wantOutInk {
		t.Fatalf("outgoing gutter ink = %+v/%+v, want %+v", stOut.thread, stOut.ring, wantOutInk)
	}
	if stIn.thread != wantInInk || stIn.knot != wantInInk {
		t.Fatalf("incoming gutter ink = %+v/%+v, want %+v", stIn.thread, stIn.knot, wantInInk)
	}
	if ContrastRatio(stOut.thread, bg) < 3.0 || ContrastRatio(stIn.thread, bg) < 3.0 {
		t.Fatalf("directional gutter inks must meet 3:1 over background")
	}
	if stOut.headerCenterY <= 0 || stOut.headerBottomY <= stOut.headerCenterY || stIn.headerCenterY <= 0 {
		t.Fatalf("expected real header geometry fields, out=%+v in=%+v", stOut, stIn)
	}
	bcastPC := &timelinePeerCard{Direction: client.PeerDirectionBroadcastIn, Kind: protocol.PeerMsgInfo}
	stBcast := app.peerSelvedgeStateFor(nil, nil, bcastPC, -1, false)
	if !stBcast.isBroadcast || stBcast.isOutgoing || stBcast.mark != client.PeerMarkSpanIn {
		t.Fatalf("unexpected broadcast_in selvedge state: %+v", stBcast)
	}
}

func TestPeerSelvedgeStaticDeterminismReduceMotionLiveAndTinyRects(t *testing.T) {
	baseNow := time.Date(2026, 12, 12, 14, 0, 0, 0, time.UTC)
	spec := BuiltinThemes()[0]
	kindFg := spec.Tokens.StatusWorking
	baseState := peerSelvedgeState{
		mark:      client.PeerMarkArrive,
		knot:      kindFg,
		ring:      kindFg.Alpha(0.85),
		thread:    kindFg.MixOklab(spec.UI.TextMuted, 0.35).Alpha(0.55),
		live:      PeerRelayStitchColor(spec, kindFg),
		snag:      spec.Tokens.StatusApproval.Alpha(0.90),
		coupled:   true,
		relayLive: true,
		hopKnots:  2,
		strokeW:   GlyphStrokeWeight(spec.Dark) * 0.9,
	}

	// 1. Headless/static (!animate) and ReduceMotion modes must be 100% static
	//    with zero pending frames/timers and pixel-identical output across Advance.
	for _, tc := range []struct {
		name         string
		animate      bool
		reduceMotion bool
	}{
		{name: "static-headless", animate: false, reduceMotion: false},
		{name: "reduce-motion", animate: true, reduceMotion: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			view := func() {
				ui.Box().Style(style.Width(40), style.Height(48), style.Background(spec.UI.Background)).Children(func() {
					ui.Box().Key("selvedge-gutter").Style(style.Width(peerGutterW), style.Height(48)).Draw(func(p *ui.Painter, r ui.Rect) {
						drawPeerSelvedge(p, r, baseState, tc.animate, tc.reduceMotion, false)
					})
				})
			}
			tt := ui.NewTesterWith(view, 40, 48, ui.TesterOptions{
				Now:          baseNow,
				ReduceMotion: tc.reduceMotion,
				Preferences:  ui.Preferences{ReduceMotion: tc.reduceMotion},
			})
			if tt.FrameRequested() || tt.Timers() > 0 {
				t.Fatalf("%s: expected zero pending frames/timers, frameReq=%v timers=%d", tc.name, tt.FrameRequested(), tt.Timers())
			}
			imgA := cloneRGBA(tt.Image())
			tt.Advance(500 * time.Millisecond)
			tt.Frame()
			imgB := cloneRGBA(tt.Image())
			if !imageRGBAEqual(imgA, imgB) {
				t.Fatalf("%s: expected static selvedge pixels to remain identical across Advance", tc.name)
			}
		})
	}

	// 2. Live coupled mode schedules animation frames, marches pixels across Advance,
	//    and settles completely idle once relayLive transitions to false.
	liveSig := ui.NewSignal(true)
	liveView := func() {
		ui.Box().Style(style.Width(40), style.Height(48), style.Background(spec.UI.Background)).Children(func() {
			gutter := ui.Box().Key("selvedge-live").Style(style.Width(peerGutterW), style.Height(48))
			isLive := true
			ui.Effect(func() {
				isLive = liveSig.Get()
				gutter.Repaint()
			})
			gutter.Draw(func(p *ui.Painter, r ui.Rect) {
				st := baseState
				st.relayLive = isLive
				drawPeerSelvedge(p, r, st, true, false, false)
			})
		})
	}
	ttLive := ui.NewTesterWith(liveView, 40, 48, ui.TesterOptions{Now: baseNow})
	if !ttLive.FrameRequested() && ttLive.Timers() == 0 {
		t.Fatal("expected live coupled selvedge stitch to schedule animation frames")
	}
	liveA := cloneRGBA(ttLive.Image())
	ttLive.Advance(350 * time.Millisecond)
	liveB := cloneRGBA(ttLive.Image())
	if imageRGBAEqual(liveA, liveB) {
		t.Fatal("expected live coupled selvedge stitch pixels to advance over time")
	}
	liveSig.Set(false)
	ttLive.Frame()
	ttLive.Advance(350 * time.Millisecond)
	if ttLive.FrameRequested() || ttLive.Timers() > 0 {
		t.Fatal("expected coupled selvedge stitch to settle idle once relayLive=false")
	}

	// 3. All five marks, expanded tie-off, capsule basting, route bridges, quote
	//    stitch, file glyph, and tiny-rect guards paint cleanly without panics.
	allMarksView := func() {
		ui.Column().Style(style.Width(240), style.Height(260), style.Background(spec.UI.Background), style.Gap(4)).Children(func() {
			for _, mark := range []client.PeerSelvedgeMark{
				client.PeerMarkArrive,
				client.PeerMarkDepart,
				client.PeerMarkSpanIn,
				client.PeerMarkSpanOut,
				client.PeerMarkSnag,
			} {
				m := mark
				ui.Box().Style(style.Width(peerGutterW), style.Height(40)).Draw(func(p *ui.Painter, r ui.Rect) {
					st := baseState
					st.mark = m
					st.coupled = false
					st.relayLive = false
					st.expanded = true
					drawPeerSelvedge(p, r, st, false, false, false)
				})
			}
			// Tiny-rect guards (must be no-ops without panic).
			ui.Box().Style(style.Width(4), style.Height(4)).Draw(func(p *ui.Painter, r ui.Rect) {
				drawPeerSelvedge(p, ui.Rect{X: 0, Y: 0, W: 0, H: 0}, baseState, false, false, false)
				drawPeerSelvedge(p, ui.Rect{X: 0, Y: 0, W: 10, H: 26}, baseState, false, false, false)
				drawPeerSelvedge(p, ui.Rect{X: 0, Y: 0, W: peerGutterW, H: 4}, baseState, false, false, false)
				drawPeerRouteBridge(p, ui.Rect{X: 0, Y: 0, W: 4, H: 4}, baseState.thread, baseState.knot, false)
				drawPeerQuoteStitch(p, ui.Rect{X: 0, Y: 0, W: 4, H: 4}, spec.UI.TextMuted.Alpha(0.55))
				drawPeerFileGlyph(p, ui.Rect{X: 0, Y: 0, W: 2, H: 2}, spec.UI.TextMuted)
				_ = peerCardOutlinePath(ui.Rect{X: 0, Y: 0, W: 0, H: 0}, 0.5)
			})
			// Standard auxiliary glyphs.
			ui.Row().Style(style.Gap(8)).Children(func() {
				ui.Box().Style(style.Width(36), style.Height(12)).Draw(func(p *ui.Painter, r ui.Rect) {
					drawPeerRouteBridge(p, r, baseState.thread, baseState.knot, false)
				})
				ui.Box().Style(style.Width(36), style.Height(12)).Draw(func(p *ui.Painter, r ui.Rect) {
					drawPeerRouteBridge(p, r, baseState.thread, baseState.knot, true)
				})
				ui.Box().Style(style.Width(80), style.Height(26)).Draw(func(p *ui.Painter, r ui.Rect) {
					p.StrokePath(peerCardOutlinePath(r, 0.5).Dash(0, 3.5, 3), 1, spec.UI.TextMuted.Alpha(0.50))
				})
				ui.Box().Style(style.Width(40), style.Height(20)).Draw(func(p *ui.Painter, r ui.Rect) {
					drawPeerQuoteStitch(p, r, spec.UI.TextMuted.Alpha(0.55))
				})
				ui.Box().Style(style.Width(8), style.Height(10)).Draw(func(p *ui.Painter, r ui.Rect) {
					drawPeerFileGlyph(p, r, spec.UI.TextMuted)
				})
			})
		})
	}
	ttAll := ui.NewTesterWith(allMarksView, 240, 260, ui.TesterOptions{Now: baseNow})
	if ttAll.FrameRequested() || ttAll.Timers() > 0 {
		t.Fatal("expected static glyph showcase to request zero frames/timers")
	}
}

func TestPeerDirectionColorsBadgesBordersAndStitchMeetWCAGAcrossThemes(t *testing.T) {
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()

	for _, spec := range BuiltinThemes() {
		bg := peerTimelineBackground(spec)
		incomingInk, outgoingInk, incomingBorder, outgoingBorder := app.peerDirectionColors(spec)
		if r := ContrastRatio(incomingInk, bg); r < 3.0 {
			t.Errorf("%s incoming gutter/border ink %.2f:1 < 3.0:1", spec.Name, r)
		}
		if r := ContrastRatio(outgoingInk, bg); r < 3.0 {
			t.Errorf("%s outgoing gutter ink %.2f:1 < 3.0:1", spec.Name, r)
		}
		if r := ContrastRatio(incomingBorder, bg); r < 3.0 {
			t.Errorf("%s incoming card border %.2f:1 < 3.0:1", spec.Name, r)
		}
		if r := ContrastRatio(outgoingBorder, spec.Tokens.CardBg); r < 3.0 {
			t.Errorf("%s outgoing card border %.2f:1 < 3.0:1", spec.Name, r)
		}
		if r := ContrastRatio(EnsureContrast(peerTimelineTextMuted(spec), spec.Tokens.TrayBg, 3.0), spec.Tokens.TrayBg); r < 3.0 {
			t.Errorf("%s quote stitch %.2f:1 < 3.0:1", spec.Name, r)
		}

		lblIn, fgIn, bgIn := app.peerCardDirectionBadge(spec, client.PeerDirectionIncoming)
		lblOut, fgOut, bgOut := app.peerCardDirectionBadge(spec, client.PeerDirectionOutgoing)
		if lblIn != "↘ Received" || lblOut != "↗ Sent" {
			t.Errorf("%s direction badges = %q/%q", spec.Name, lblIn, lblOut)
		}
		if r := ContrastRatio(fgIn, bgIn); r < 4.5 {
			t.Errorf("%s incoming badge contrast %.2f:1 < 4.5:1", spec.Name, r)
		}
		if r := ContrastRatio(fgOut, bgOut); r < 4.5 {
			t.Errorf("%s outgoing badge contrast %.2f:1 < 4.5:1", spec.Name, r)
		}
		if r := ContrastRatio(ContrastInk(peerTimelineAccent(spec)), peerTimelineAccent(spec)); r < 4.5 {
			t.Errorf("%s This-thread chip %.2f:1 < 4.5:1", spec.Name, r)
		}
	}
}
