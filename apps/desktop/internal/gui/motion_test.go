package gui

import (
	"bytes"
	"encoding/json"
	"image"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/pkg/protocol"
)

func imageRGBAEqual(a, b *image.RGBA) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Bounds() == b.Bounds() && bytes.Equal(a.Pix, b.Pix)
}

func cloneRGBA(src *image.RGBA) *image.RGBA {
	if src == nil {
		return nil
	}
	dst := image.NewRGBA(src.Bounds())
	copy(dst.Pix, src.Pix)
	return dst
}

func TestMotionTokensInvariants(t *testing.T) {
	specMotion := GeneratedMetrics().Motion
	if MotionDurationMicro != time.Duration(specMotion.MicroMs)*time.Millisecond {
		t.Fatalf("MotionDurationMicro = %v, want %dms", MotionDurationMicro, specMotion.MicroMs)
	}
	if MotionDurationFast != time.Duration(specMotion.FastMs)*time.Millisecond {
		t.Fatalf("MotionDurationFast = %v, want %dms", MotionDurationFast, specMotion.FastMs)
	}
	if MotionDurationContent != time.Duration(specMotion.ContentMs)*time.Millisecond {
		t.Fatalf("MotionDurationContent = %v, want %dms", MotionDurationContent, specMotion.ContentMs)
	}
	if MotionDurationModal != time.Duration(specMotion.ModalMs)*time.Millisecond {
		t.Fatalf("MotionDurationModal = %v, want %dms", MotionDurationModal, specMotion.ModalMs)
	}
	if MotionDurationExitFast != time.Duration(specMotion.ExitFastMs)*time.Millisecond {
		t.Fatalf("MotionDurationExitFast = %v, want %dms", MotionDurationExitFast, specMotion.ExitFastMs)
	}
	if MotionDurationExitModal != time.Duration(specMotion.ExitModalMs)*time.Millisecond {
		t.Fatalf("MotionDurationExitModal = %v, want %dms", MotionDurationExitModal, specMotion.ExitModalMs)
	}
	if MotionDurationRouteEnter != time.Duration(specMotion.RouteEnterMs)*time.Millisecond {
		t.Fatalf("MotionDurationRouteEnter = %v, want %dms", MotionDurationRouteEnter, specMotion.RouteEnterMs)
	}
	if MotionDurationRouteExit != time.Duration(specMotion.RouteExitMs)*time.Millisecond {
		t.Fatalf("MotionDurationRouteExit = %v, want %dms", MotionDurationRouteExit, specMotion.RouteExitMs)
	}
	if MotionDurationTabEnter != time.Duration(specMotion.TabEnterMs)*time.Millisecond {
		t.Fatalf("MotionDurationTabEnter = %v, want %dms", MotionDurationTabEnter, specMotion.TabEnterMs)
	}
	if MotionDurationTabExit != time.Duration(specMotion.TabExitMs)*time.Millisecond {
		t.Fatalf("MotionDurationTabExit = %v, want %dms", MotionDurationTabExit, specMotion.TabExitMs)
	}
	if MotionDurationToastEnter != time.Duration(specMotion.ToastEnterMs)*time.Millisecond {
		t.Fatalf("MotionDurationToastEnter = %v, want %dms", MotionDurationToastEnter, specMotion.ToastEnterMs)
	}
	if MotionDurationToastExit != time.Duration(specMotion.ToastExitMs)*time.Millisecond {
		t.Fatalf("MotionDurationToastExit = %v, want %dms", MotionDurationToastExit, specMotion.ToastExitMs)
	}
	if MotionDurationShuttleSweep != time.Duration(specMotion.ShuttleSweepMs)*time.Millisecond {
		t.Fatalf("MotionDurationShuttleSweep = %v, want %dms", MotionDurationShuttleSweep, specMotion.ShuttleSweepMs)
	}
	if MotionStaggerStep != time.Duration(specMotion.StaggerStepMs)*time.Millisecond {
		t.Fatalf("MotionStaggerStep = %v, want %dms", MotionStaggerStep, specMotion.StaggerStepMs)
	}
	if MotionStaggerMaxItems != specMotion.StaggerMaxItems {
		t.Fatalf("MotionStaggerMaxItems = %d, want %d", MotionStaggerMaxItems, specMotion.StaggerMaxItems)
	}

	durations := map[string]time.Duration{
		"MotionDurationMicro":      MotionDurationMicro,
		"MotionDurationFast":       MotionDurationFast,
		"MotionDurationModal":      MotionDurationModal,
		"MotionDurationExitFast":   MotionDurationExitFast,
		"MotionDurationExitModal":  MotionDurationExitModal,
		"MotionDurationContent":    MotionDurationContent,
		"MotionDurationRouteEnter": MotionDurationRouteEnter,
		"MotionDurationRouteExit":  MotionDurationRouteExit,
		"MotionDurationTabEnter":   MotionDurationTabEnter,
		"MotionDurationTabExit":    MotionDurationTabExit,
		"MotionDurationToastEnter": MotionDurationToastEnter,
		"MotionDurationToastExit":  MotionDurationToastExit,
	}
	for name, d := range durations {
		if d <= 0 || d > 250*time.Millisecond {
			t.Fatalf("%s = %v, want restrained duration in (0, 250ms]", name, d)
		}
	}
	if MotionDurationShuttleSweep <= 0 || MotionDurationShuttleSweep > 400*time.Millisecond {
		t.Fatalf("MotionDurationShuttleSweep = %v, want restrained shuttle sweep in (0, 400ms]", MotionDurationShuttleSweep)
	}
	if MotionDurationExitFast > MotionDurationFast {
		t.Fatalf("expected ExitFast (%v) <= Fast (%v)", MotionDurationExitFast, MotionDurationFast)
	}
	if MotionDurationExitModal > MotionDurationModal {
		t.Fatalf("expected ExitModal (%v) <= Modal (%v)", MotionDurationExitModal, MotionDurationModal)
	}
	if MotionDurationRouteExit > MotionDurationRouteEnter {
		t.Fatalf("expected RouteExit (%v) <= RouteEnter (%v)", MotionDurationRouteExit, MotionDurationRouteEnter)
	}
	if MotionDurationTabExit > MotionDurationTabEnter {
		t.Fatalf("expected TabExit (%v) <= TabEnter (%v)", MotionDurationTabExit, MotionDurationTabEnter)
	}
	if MotionDurationToastExit > MotionDurationToastEnter {
		t.Fatalf("expected ToastExit (%v) <= ToastEnter (%v)", MotionDurationToastExit, MotionDurationToastEnter)
	}

	for _, ez := range []struct {
		name string
		fn   ui.Easing
	}{
		{"easeOutQuart", motionEaseOutQuart()},
		{"easeOutQuint", motionEaseOutQuint()},
		{"easeOutExpo", motionEaseOutExpo()},
	} {
		if ez.fn == nil {
			t.Fatalf("%s returned nil easing", ez.name)
		}
		if v0 := ez.fn(0); v0 < -1e-4 || v0 > 1e-4 {
			t.Fatalf("%s(0) = %v, want 0", ez.name, v0)
		}
		if v1 := ez.fn(1); v1 < 1-1e-4 || v1 > 1+1e-4 {
			t.Fatalf("%s(1) = %v, want 1", ez.name, v1)
		}
		// Verify exponential deceleration without overshoot (strictly > linear, <= 1).
		prev := float32(0)
		for _, sample := range []float32{0.1, 0.25, 0.5, 0.75, 0.9} {
			val := ez.fn(sample)
			if val <= sample {
				t.Fatalf("%s(%v) = %v, expected ease-out deceleration > %v", ez.name, sample, val, sample)
			}
			if val < prev || val > 1.0001 {
				t.Fatalf("%s(%v) = %v out of monotonic [0,1] bounds (prev=%v)", ez.name, sample, val, prev)
			}
			prev = val
		}
	}

	colorsOnly := transitionInteractiveColors()
	if !colorsOnly.Colors || colorsOnly.Pose || colorsOnly.Opacity || colorsOnly.Flip {
		t.Fatalf("transitionInteractiveColors must animate colors only: %+v", colorsOnly)
	}
	if !colorsOnly.Animation.Oklab || colorsOnly.Animation.Duration != MotionDurationMicro {
		t.Fatalf("transitionInteractiveColors must use Oklab micro duration: %+v", colorsOnly.Animation)
	}

	named := map[string]motionTransition{
		"modalBackdrop":     transitionModalBackdrop(),
		"popover":           transitionPopover(),
		"toast":             transitionToast(),
		"overlayBar":        transitionOverlayBar(),
		"inlineBanner":      transitionInlineBanner(),
		"inlineTray":        transitionInlineTray(),
		"disclosureBody":    transitionDisclosureBody(),
		"viewCrossfade":     transitionViewCrossfade(),
		"shellFade":         transitionShellFade(),
		"sidebarRow":        transitionSidebarRow(),
		"composerSecondary": transitionComposerActionSecondary(),
		"composerGlyph":     transitionComposerGlyph(),
	}
	for name, tr := range named {
		if !tr.Colors {
			t.Fatalf("%s must enable Colors to avoid implicit layout Position/Size animation", name)
		}
		if len(tr.Enter) == 0 || len(tr.Exit) == 0 {
			t.Fatalf("%s must define both Enter and Exit motions", name)
		}
		if tr.ExitDuration > tr.Animation.Duration {
			t.Fatalf("%s exit duration (%v) must not exceed enter duration (%v)", name, tr.ExitDuration, tr.Animation.Duration)
		}
		if !tr.Animation.Oklab {
			t.Fatalf("%s must enable Oklab color interpolation", name)
		}
	}

	toastTr := transitionToast()
	if toastTr.Animation.Duration != MotionDurationToastEnter || toastTr.ExitDuration != MotionDurationToastExit {
		t.Fatalf("transitionToast durations = (%v, %v), want (%v, %v)",
			toastTr.Animation.Duration, toastTr.ExitDuration, MotionDurationToastEnter, MotionDurationToastExit)
	}
	discTr := transitionDisclosureBody()
	if !discTr.ClipInset {
		t.Fatalf("transitionDisclosureBody must enable ClipInset for smooth height/clip reveal")
	}
	rowTr := transitionSidebarRow()
	if !rowTr.Position || !rowTr.Pose {
		t.Fatalf("transitionSidebarRow must enable Position and Pose for reorder glides: %+v", rowTr)
	}
	tlTr := transitionTimelineEntry()
	if !tlTr.Colors || !tlTr.Opacity || !tlTr.Pose || len(tlTr.Enter) == 0 || len(tlTr.Exit) != 0 {
		t.Fatalf("transitionTimelineEntry must define Enter-only fade+pose without Exit ghosts: %+v", tlTr)
	}
	matchTr := transitionMatchIndicator(struct{ k string }{k: "probe"})
	if matchTr.Match == nil || !matchTr.Position || !matchTr.Colors || !matchTr.Radius {
		t.Fatalf("transitionMatchIndicator invalid: %+v", matchTr)
	}
	primTr := transitionComposerActionPrimary(composerPrimaryActionMatchKey{})
	if primTr.Match == nil || !primTr.ScaleContent || !primTr.Radius || !primTr.Position {
		t.Fatalf("transitionComposerActionPrimary invalid: %+v", primTr)
	}

	pop := transitionPopover()
	if !pop.Flip {
		t.Fatalf("transitionPopover must enable Flip")
	}
	spring := motionModalSpring()
	if spring.Spring.Bounce != 0 || spring.Spring.Duration != MotionDurationModal {
		t.Fatalf("motionModalSpring must be critically damped (Bounce=0, Duration=%v), got %+v", MotionDurationModal, spring.Spring)
	}
	numCT := contentTransitionNumeric()
	if !numCT.Numeric || numCT.Animation.Duration != MotionDurationContent {
		t.Fatalf("contentTransitionNumeric invalid: %+v", numCT)
	}
}

func TestMotionDefaultsEnabledForDesktopWindow(t *testing.T) {
	desktopApp := New(Options{Headless: false, InitialLocale: "en-US"})
	defer desktopApp.Close()
	if !desktopApp.motionEnabled {
		t.Fatal("expected motion enabled by default for real desktop windows (Headless: false)")
	}

	headlessDefault := New(Options{Headless: true, InitialLocale: "en-US"})
	defer headlessDefault.Close()
	if headlessDefault.motionEnabled {
		t.Fatal("expected motion disabled by default in headless mode unless EnableMotion: true")
	}

	headlessMotion := New(Options{Headless: true, EnableMotion: true, InitialLocale: "en-US"})
	defer headlessMotion.Close()
	if !headlessMotion.motionEnabled {
		t.Fatal("expected motion enabled when Headless: true with EnableMotion: true")
	}
}

func TestMotionModalEnterExitSettlesCleanly(t *testing.T) {
	app := New(Options{
		Headless:      true,
		EnableMotion:  true,
		InitialLocale: "en-US",
	})
	defer app.Close()

	baseNow := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	tt := ui.NewTesterWith(app.View, 1280, 760, ui.TesterOptions{Now: baseNow})
	if tt.FrameRequested() {
		t.Fatal("expected initial boot frame to stay idle without startup motion spin")
	}

	// Open Project modal -> backdrop fade + panel spring entrance must activate.
	app.openProjectModal(false)
	tt.Frame()
	if !tt.FrameRequested() {
		t.Fatal("expected active enter animation frame pending immediately after opening modal")
	}

	tt.Advance(50 * time.Millisecond)
	midEnterImg := cloneRGBA(tt.Image())

	tt.Advance(450 * time.Millisecond)
	settledEnterImg := cloneRGBA(tt.Image())
	if imageRGBAEqual(midEnterImg, settledEnterImg) {
		t.Fatal("expected modal enter transition pixels to progress between 50ms and settled state")
	}
	if tt.FrameRequested() {
		t.Fatal("expected modal enter transition to settle completely idle after 500ms")
	}

	// Dismiss modal with Escape -> backdrop exit fade must run and clean up completely.
	tt.Key(0, ui.KeyEscape)
	if ensureBool(&app.projectModalOpen).Get() {
		t.Fatal("expected Escape to close project modal")
	}
	if !tt.FrameRequested() {
		t.Fatal("expected exit fade animation pending right after dismissing modal")
	}

	tt.Advance(50 * time.Millisecond)
	midExitImg := cloneRGBA(tt.Image())

	tt.Advance(400 * time.Millisecond)
	settledExitImg := cloneRGBA(tt.Image())
	if imageRGBAEqual(midExitImg, settledExitImg) {
		t.Fatal("expected modal exit fade pixels to progress between 50ms and cleared state")
	}
	if tt.FrameRequested() {
		t.Fatal("expected modal exit ghost to clean up and leave tester idle")
	}
}

func TestMotionToastShellSettingsPanelsAndDrawersSettleIdle(t *testing.T) {
	app := New(Options{
		Headless:      true,
		EnableMotion:  true,
		InitialLocale: "en-US",
	})
	defer app.Close()

	baseNow := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	tt := ui.NewTesterWith(app.View, 1280, 760, ui.TesterOptions{Now: baseNow})
	if tt.FrameRequested() {
		t.Fatal("expected initial frame idle")
	}

	// 1. Toast enter and exit
	app.showToast("Transition verified", false)
	tt.Frame()
	if !tt.FrameRequested() {
		t.Fatal("expected toast enter animation pending")
	}
	tt.Advance(400 * time.Millisecond)
	if tt.FrameRequested() {
		t.Fatal("expected toast enter animation settled idle")
	}
	app.clearToast()
	tt.Frame()
	if !tt.FrameRequested() {
		t.Fatal("expected toast exit animation pending")
	}
	tt.Advance(400 * time.Millisecond)
	if tt.FrameRequested() {
		t.Fatal("expected toast exit animation settled idle")
	}

	// 2. Workspace <-> Settings shell crossfade & Settings page crossfade
	app.openSettings(settingsPageGeneral)
	tt.Frame()
	if !tt.FrameRequested() {
		t.Fatal("expected Settings shell crossfade pending")
	}
	tt.Advance(450 * time.Millisecond)
	if tt.FrameRequested() {
		t.Fatal("expected Settings shell crossfade settled idle")
	}

	app.selectSettingsPage(settingsPageAppearance)
	tt.Frame()
	if !tt.FrameRequested() {
		t.Fatal("expected Settings page crossfade pending")
	}
	tt.Advance(450 * time.Millisecond)
	if tt.FrameRequested() {
		t.Fatal("expected Settings page crossfade settled idle")
	}

	app.closeSettings()
	tt.Frame()
	if !tt.FrameRequested() {
		t.Fatal("expected returning to workspace crossfade pending")
	}
	tt.Advance(450 * time.Millisecond)
	if tt.FrameRequested() {
		t.Fatal("expected workspace return settled idle")
	}

	// 3. Right panel open slide-in, tab crossfade & sidebar Attention/Projects view crossfade
	app.rightPanelOpen = true
	app.notifyShell()
	app.notifyDiff()
	tt.Frame()
	if !tt.FrameRequested() {
		t.Fatal("expected opening right panel slide-in animation pending")
	}
	tt.Advance(450 * time.Millisecond)
	if tt.FrameRequested() {
		t.Fatal("expected opening right panel slide-in settled idle")
	}

	app.rightTab = rightTabFiles
	app.notifyDiff()
	tt.Frame()
	if !tt.FrameRequested() {
		t.Fatal("expected right panel tab crossfade pending")
	}
	tt.Advance(450 * time.Millisecond)
	if tt.FrameRequested() {
		t.Fatal("expected right panel tab crossfade settled idle")
	}

	app.sidebarView = "attention"
	app.notifySidebar()
	tt.Frame()
	if !tt.FrameRequested() {
		t.Fatal("expected sidebar view crossfade pending")
	}
	tt.Advance(450 * time.Millisecond)
	if tt.FrameRequested() {
		t.Fatal("expected sidebar view crossfade settled idle")
	}

	// 4. Terminal drawer, sidebar, and right panel reopen slide-in & settle
	app.toggleTerminal(true)
	tt.Frame()
	if !tt.FrameRequested() {
		t.Fatal("expected terminal drawer entrance animation pending")
	}
	tt.Advance(450 * time.Millisecond)
	if tt.FrameRequested() {
		t.Fatal("expected terminal drawer entrance settled idle")
	}

	app.sidebarOpen = false
	app.notifyShell()
	tt.Frame()
	tt.Advance(300 * time.Millisecond)
	app.sidebarOpen = true
	app.notifyShell()
	tt.Frame()
	if !tt.FrameRequested() {
		t.Fatal("expected reopened sidebar slide-in animation pending")
	}
	tt.Advance(450 * time.Millisecond)
	if tt.FrameRequested() {
		t.Fatal("expected reopened sidebar slide-in settled idle")
	}

	app.rightPanelOpen = false
	app.notifyShell()
	tt.Frame()
	tt.Advance(300 * time.Millisecond)
	app.rightPanelOpen = true
	app.notifyShell()
	tt.Frame()
	if !tt.FrameRequested() {
		t.Fatal("expected reopened right panel slide-in animation pending")
	}
	tt.Advance(450 * time.Millisecond)
	if tt.FrameRequested() {
		t.Fatal("expected reopened right panel slide-in settled idle")
	}

	// 5. Anchored popover (Commit popover) enter & exit settle
	ensureBool(&app.commitPopoverOpen).Set(true)
	app.notifyOverlay()
	tt.Frame()
	if !tt.FrameRequested() {
		t.Fatal("expected commit popover enter animation pending")
	}
	tt.Advance(400 * time.Millisecond)
	if tt.FrameRequested() {
		t.Fatal("expected commit popover enter settled idle")
	}
	ensureBool(&app.commitPopoverOpen).Set(false)
	tt.Frame()
	if !tt.FrameRequested() {
		t.Fatal("expected commit popover exit animation pending")
	}
	tt.Advance(400 * time.Millisecond)
	if tt.FrameRequested() {
		t.Fatal("expected commit popover exit settled idle")
	}

	// 6. Anchored composer popovers (Access, Place/Where, Model) enter & exit settle cleanly
	for _, tc := range []struct {
		name  string
		open  func()
		close func()
	}{
		{"access", func() { app.openAccessPopover() }, func() { app.closeAccessPopover() }},
		{"where", func() { app.openWherePopover() }, func() { app.closeWherePopover() }},
		{"model", func() { app.openModelPicker() }, func() { app.closeModelPicker() }},
	} {
		tc.open()
		tt.Frame()
		if !tt.FrameRequested() {
			t.Fatalf("expected %s popover enter animation pending", tc.name)
		}
		tt.Advance(400 * time.Millisecond)
		if tt.FrameRequested() {
			t.Fatalf("expected %s popover enter settled idle", tc.name)
		}
		tc.close()
		tt.Frame()
		if !tt.FrameRequested() {
			t.Fatalf("expected %s popover exit animation pending", tc.name)
		}
		tt.Advance(400 * time.Millisecond)
		if tt.FrameRequested() {
			t.Fatalf("expected %s popover exit settled idle", tc.name)
		}
	}
}

func TestMotionReduceMotionDisablesSpatialTravelAndKeepsControlsClickable(t *testing.T) {
	app := New(Options{
		Headless:      true,
		EnableMotion:  true,
		InitialLocale: "en-US",
	})
	defer app.Close()

	baseNow := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	tt := ui.NewTesterWith(app.View, 920, 580, ui.TesterOptions{
		Now:          baseNow,
		ReduceMotion: true,
		Preferences:  ui.Preferences{ReduceMotion: true},
	})
	if tt.FrameRequested() {
		t.Fatal("expected initial frame idle under ReduceMotion")
	}

	// Open Project modal at minimum 920x580 viewport under ReduceMotion.
	app.openProjectModal(false)
	tt.Frame()

	initialRect, ok := tt.Find(app.msgs().ProjectModalTitle())
	if !ok {
		t.Fatal("expected project modal title visible immediately under ReduceMotion")
	}

	tt.Advance(450 * time.Millisecond)
	settledRect, ok := tt.Find(app.msgs().ProjectModalTitle())
	if !ok {
		t.Fatal("expected project modal title visible after settling under ReduceMotion")
	}
	if initialRect != settledRect {
		t.Fatalf("under ReduceMotion, modal spatial bounds must not shift: initial=%+v settled=%+v", initialRect, settledRect)
	}
	if tt.FrameRequested() {
		t.Fatal("expected ReduceMotion modal opacity fade to settle cleanly")
	}

	// Cancel button must remain cleanly clickable at 920x580.
	if err := tt.Click(app.msgs().CommonCancel()); err != nil {
		t.Fatalf("click Cancel under ReduceMotion at 920x580: %v", err)
	}
	if ensureBool(&app.projectModalOpen).Get() {
		t.Fatal("expected Cancel click to close project modal")
	}
	tt.Advance(450 * time.Millisecond)
	if tt.FrameRequested() {
		t.Fatal("expected closed modal to settle cleanly under ReduceMotion")
	}
}

func settleTesterIdle(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	for range 45 {
		if !tt.FrameRequested() {
			return
		}
		tt.Advance(20 * time.Millisecond)
	}
	if tt.FrameRequested() {
		t.Fatalf("%s: expected animation frames to settle completely idle", label)
	}
}

func TestMotionSlidingIndicatorsAndSettingsNavSettleIdle(t *testing.T) {
	app := New(Options{
		Headless:      true,
		EnableMotion:  true,
		InitialLocale: "en-US",
	})
	defer app.Close()

	baseNow := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	tt := ui.NewTesterWith(app.View, 1380, 860, ui.TesterOptions{Now: baseNow})
	settleTesterIdle(t, tt, "boot")

	// 1. Right panel tabs: Diff -> Files -> Plan slide indicator via Match and settle idle.
	app.rightPanelOpen = true
	app.notifyShell()
	app.notifyDiff()
	tt.Frame()
	settleTesterIdle(t, tt, "right-panel-open")

	if err := tt.Click(app.msgs().RightTabFiles(len(app.diffFiles))); err != nil {
		t.Fatalf("click Files tab: %v", err)
	}
	if !tt.FrameRequested() {
		t.Fatal("expected sliding Match indicator animation pending after switching right panel tab")
	}
	tt.Advance(40 * time.Millisecond)
	midTabImg := cloneRGBA(tt.Image())
	settleTesterIdle(t, tt, "right-tab-files")
	settledTabImg := cloneRGBA(tt.Image())
	if imageRGBAEqual(midTabImg, settledTabImg) {
		t.Fatal("expected right panel tab Match indicator pixels to progress from 40ms to settled state")
	}

	// 2. Settings Nav rail + Segmented controls slide Match indicator cleanly.
	app.openSettings(settingsPageGeneral)
	tt.Frame()
	settleTesterIdle(t, tt, "open-settings")

	if err := tt.Click(app.msgs().SettingsPageAppearance()); err != nil {
		t.Fatalf("click Appearance nav tab: %v", err)
	}
	if !tt.FrameRequested() {
		t.Fatal("expected Settings nav Match shuttle rail & page crossfade pending")
	}
	tt.Advance(40 * time.Millisecond)
	midNavImg := cloneRGBA(tt.Image())
	settleTesterIdle(t, tt, "settings-appearance")
	settledNavImg := cloneRGBA(tt.Image())
	if imageRGBAEqual(midNavImg, settledNavImg) {
		t.Fatal("expected Settings nav Match indicator & page pixels to progress between 40ms and settled")
	}

	// Segmented control in Appearance (e.g., Default Sidebar View: Projects -> Attention).
	attnSeg, okAttn := tt.AccessByRole(ui.RoleRadio, app.msgs().SidebarViewAttention())
	if !okAttn {
		t.Fatal("expected Attention segment RoleRadio accessible")
	}
	tt.ClickAt(ui.Point{X: attnSeg.Bounds.X + attnSeg.Bounds.W*0.5, Y: attnSeg.Bounds.Y + attnSeg.Bounds.H*0.5})
	if !tt.FrameRequested() {
		t.Fatal("expected segmented control Match indicator animation pending")
	}
	tt.Advance(40 * time.Millisecond)
	midSegImg := cloneRGBA(tt.Image())
	settleTesterIdle(t, tt, "segmented-attention")
	settledSegImg := cloneRGBA(tt.Image())
	if imageRGBAEqual(midSegImg, settledSegImg) {
		t.Fatal("expected segmented control Match indicator pixels to progress between 40ms and settled")
	}
	if app.SidebarView() != "attention" {
		t.Fatalf("expected SidebarView = attention, got %q", app.SidebarView())
	}

	// 3. Under OS ReduceMotion, switching tabs & segments skips spatial travel and keeps bounds/clicks crisp.
	tt.SetReduceMotion(true)
	projSeg, okProj := tt.AccessByRole(ui.RoleRadio, app.msgs().SidebarViewProjects())
	if !okProj {
		t.Fatal("expected Projects segment RoleRadio accessible")
	}
	tt.ClickAt(ui.Point{X: projSeg.Bounds.X + projSeg.Bounds.W*0.5, Y: projSeg.Bounds.Y + projSeg.Bounds.H*0.5})
	settleTesterIdle(t, tt, "segmented-projects-rm")
	if app.SidebarView() != "projects" {
		t.Fatalf("expected SidebarView = projects under ReduceMotion, got %q", app.SidebarView())
	}

	app.closeSettings()
	tt.Frame()
	settleTesterIdle(t, tt, "close-settings-rm")

	diffAccBefore, okDiff := tt.AccessByRole(ui.RoleTab, app.msgs().RightTabDiff())
	if !okDiff {
		t.Fatal("expected Diff tab accessible under ReduceMotion")
	}
	if err := tt.Click(app.msgs().RightTabDiff()); err != nil {
		t.Fatalf("click Diff tab under ReduceMotion: %v", err)
	}
	diffAccDuring, okDuring := tt.AccessByRole(ui.RoleTab, app.msgs().RightTabDiff())
	if !okDuring || diffAccBefore.Bounds != diffAccDuring.Bounds {
		t.Fatalf("under ReduceMotion tab bounds must stay static: before=%+v during=%+v", diffAccBefore.Bounds, diffAccDuring.Bounds)
	}
	settleTesterIdle(t, tt, "right-tab-diff-rm")
}

func TestMotionDisclosuresAndSidebarRowReorderSettleIdle(t *testing.T) {
	app := New(Options{
		Headless:      true,
		EnableMotion:  true,
		InitialLocale: "en-US",
	})
	defer app.Close()

	th := app.activeThread()
	if th == nil || len(app.flatThreads) < 2 {
		t.Fatal("expected active smoke thread and >=2 threads")
	}
	th.Messages = []*timelineMessage{
		{ID: 1, MsgKey: "u1", Role: protocol.RoleUser, Content: "Inspect loom motion", Done: true},
		{
			ID:          2,
			MsgKey:      "a1",
			Role:        protocol.RoleAssistant,
			Harness:     protocol.HarnessCodex,
			ThoughtText: "Checking restrained disclosure collapse curve and chevron rotation.",
			ToolCalls: []client.ToolCallState{
				{
					ToolCallID: "tc-read-1",
					Seq:        1,
					TurnID:     "t1",
					Name:       "read_file",
					Kind:       "read",
					Input:      json.RawMessage(`{"path":"apps/desktop/internal/gui/motion.go"}`),
					Output:     "package gui",
					Status:     "done",
				},
			},
			Content: "Motion audit prepared.",
			Done:    true,
		},
	}
	populateMessageActivity(th.Messages[1])
	app.planSteps = []protocol.PlanStep{
		{ID: "s1", Title: "Tokenize cubic-bezier timings", Status: "done"},
		{ID: "s2", Title: "Verify idle settle", Status: "in_progress"},
	}
	app.notifyTimeline()
	app.notifyPlan()

	baseNow := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	tt := ui.NewTesterWith(app.View, 1380, 860, ui.TesterOptions{Now: baseNow})
	settleTesterIdle(t, tt, "disclosure-boot")

	// 1. Thought disclosure expand & collapse
	if err := tt.Click("Thought"); err != nil {
		// Thought header label includes duration if present; locate via RoleButton containing "Thought".
		var thoughtBtnLabel string
		for _, acc := range tt.AccessAll() {
			if acc.Role == ui.RoleButton && len(acc.Name) >= 7 && acc.Name[:7] == "Thought" {
				thoughtBtnLabel = acc.Name
				break
			}
		}
		if thoughtBtnLabel == "" {
			t.Fatalf("missing Thought disclosure button; err=%v", err)
		}
		if err2 := tt.Click(thoughtBtnLabel); err2 != nil {
			t.Fatalf("click Thought disclosure button %q: %v", thoughtBtnLabel, err2)
		}
	}
	if !tt.FrameRequested() {
		t.Fatal("expected Thought disclosure expand animation pending")
	}
	settleTesterIdle(t, tt, "thought-expand")
	if !tt.HasText("Checking restrained disclosure collapse curve") {
		t.Fatal("expected Thought body visible after expansion")
	}

	// 2. WorkLog disclosure expand & collapse (clickable label preserved!)
	worklogLabel := "Used 1 tool"
	if err := tt.Click(worklogLabel); err != nil {
		t.Fatalf("click WorkLog summary row %q: %v", worklogLabel, err)
	}
	if !tt.FrameRequested() {
		t.Fatal("expected WorkLog disclosure expand animation pending")
	}
	settleTesterIdle(t, tt, "worklog-expand")
	if !tt.HasText("read_file") {
		t.Fatal("expected WorkLog expanded tool call read_file visible")
	}

	// 3. Plan tray disclosure expand & collapse
	planToggleAcc, okPlan := tt.AccessByRole(ui.RoleButton, "Plan · 1/2 · Verify idle settle")
	if !okPlan {
		t.Fatalf("expected Plan tray toggle button accessible")
	}
	tt.ClickAt(ui.Point{X: planToggleAcc.Bounds.X + planToggleAcc.Bounds.W*0.5, Y: planToggleAcc.Bounds.Y + planToggleAcc.Bounds.H*0.5})
	if !tt.FrameRequested() {
		t.Fatal("expected Plan tray disclosure expand animation pending")
	}
	settleTesterIdle(t, tt, "plan-tray-expand")
	if !tt.HasText("Tokenize cubic-bezier timings") {
		t.Fatal("expected Plan tray expanded step visible")
	}

	// 4. Sidebar plain thread switch must NOT bump sidebarRev, while thread reorder glides via Position and settles idle.
	for _, item := range app.flatThreads {
		item.Unread = false
	}
	beforeSidebarRev := app.sidebarRev.Peek()
	app.selectActiveThread(app.flatThreads[1])
	tt.Frame()
	if app.sidebarRev.Peek() != beforeSidebarRev {
		t.Fatalf("plain thread switch mutated sidebarRev (%d -> %d)", beforeSidebarRev, app.sidebarRev.Peek())
	}
	settleTesterIdle(t, tt, "sidebar-select-thread")

	// Switch to Recent view and reorder threads by UpdatedAt so Position glide runs cleanly.
	app.sidebarView = string(client.SidebarGroupRecent)
	app.rebuildFlatThreads()
	app.notifySidebar()
	tt.Frame()
	settleTesterIdle(t, tt, "sidebar-recent-view")

	if len(app.flatThreads) >= 2 {
		last := app.flatThreads[len(app.flatThreads)-1]
		last.UpdatedAt = baseNow.Add(10 * time.Minute)
		app.rebuildFlatThreads()
		app.notifySidebar()
		tt.Frame()
		if !tt.FrameRequested() {
			t.Fatal("expected sidebar thread reorder Position glide pending")
		}
		settleTesterIdle(t, tt, "sidebar-recent-reorder")
	}

	// Also verify Attention mode Working group transition settles cleanly without reactive violations.
	app.sidebarView = string(client.SidebarGroupAttention)
	th.Status = protocol.SessionRunning
	app.rebuildFlatThreads()
	app.notifySidebar()
	tt.Frame()
	settleTesterIdle(t, tt, "sidebar-attention-working")

	th.Status = protocol.SessionIdle
	app.rebuildFlatThreads()
	app.notifySidebar()
	tt.Frame()
	settleTesterIdle(t, tt, "sidebar-attention-idle")

	assertZeroReactiveHygiene(t, tt, "disclosures-and-sidebar-reorder")
}

func TestMotionComposerActionMorphAndTimelineEntrySettleIdle(t *testing.T) {
	app := New(Options{
		Headless:      true,
		EnableMotion:  true,
		InitialLocale: "en-US",
	})
	defer app.Close()

	th := app.activeThread()
	if th == nil || len(app.flatThreads) < 2 {
		t.Fatal("expected active thread and >=2 threads")
	}
	th.Capabilities = protocol.Capabilities{CanSteer: true, SupportsCancel: true}
	th.Status = protocol.SessionIdle
	app.composerDraft = ""
	app.notifyComposer()

	baseNow := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	tt := ui.NewTesterWith(app.View, 1280, 760, ui.TesterOptions{Now: baseNow})
	settleTesterIdle(t, tt, "composer-boot")

	// 1. Send (idle) -> Stop (running, empty draft)
	th.Status = protocol.SessionRunning
	app.notifyComposer()
	tt.Frame()
	if !tt.FrameRequested() {
		t.Fatal("expected Send -> Stop morph animation pending")
	}
	settleTesterIdle(t, tt, "composer-send-to-stop")
	if _, ok := tt.AccessByRole(ui.RoleButton, app.msgs().ComposerStop()); !ok {
		t.Fatal("expected Stop button accessible")
	}

	// 2. Stop (empty draft) -> Stop + Queue + Steer (running, has draft, CanSteer=true)
	app.composerDraft = "Pivot to cubic bezier"
	app.notifyComposer()
	tt.Frame()
	if !tt.FrameRequested() {
		t.Fatal("expected Stop -> Steer+Queue morph animation pending")
	}
	settleTesterIdle(t, tt, "composer-stop-to-steer")
	if _, ok := tt.AccessByRole(ui.RoleButton, app.msgs().ComposerSteer()); !ok {
		t.Fatal("expected Steer pill accessible")
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, app.msgs().ComposerQueue()); !ok {
		t.Fatal("expected Queue pill accessible")
	}

	// 3. CanSteer=false -> primary Queue pill
	th.Capabilities.CanSteer = false
	app.notifyComposer()
	tt.Frame()
	if !tt.FrameRequested() {
		t.Fatal("expected Steer -> Queue morph animation pending")
	}
	settleTesterIdle(t, tt, "composer-steer-to-queue")

	// 4. Back to idle Send
	th.Status = protocol.SessionIdle
	app.notifyComposer()
	tt.Frame()
	if !tt.FrameRequested() {
		t.Fatal("expected Queue -> Send morph animation pending")
	}
	settleTesterIdle(t, tt, "composer-queue-to-send")

	// 5. Timeline new message entry + thread switch settle cleanly idle
	th.Messages = append(th.Messages, &timelineMessage{
		ID:      len(th.Messages) + 100,
		MsgKey:  "entry-probe",
		Role:    protocol.RoleAssistant,
		Harness: protocol.HarnessCodex,
		Content: "New timeline entry",
		Done:    true,
	})
	app.notifyTimeline()
	tt.Frame()
	if !tt.FrameRequested() {
		t.Fatal("expected timeline message entry animation pending")
	}
	settleTesterIdle(t, tt, "timeline-entry")

	other := app.flatThreads[1]
	app.selectActiveThread(other)
	tt.Frame()
	settleTesterIdle(t, tt, "timeline-thread-switch")
}

func TestMotionSelvedgeShuttleSettlesIdleAndHonorsReduceMotion(t *testing.T) {
	app := New(Options{
		Headless:      true,
		EnableMotion:  true,
		InitialLocale: "en-US",
	})
	defer app.Close()

	th := app.activeThread()
	if th == nil {
		t.Fatal("expected active thread")
	}
	baseTS := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)

	msg := &timelineMessage{
		ID:      950,
		MsgKey:  "msg-shuttle-probe",
		Role:    protocol.RoleAssistant,
		Harness: protocol.HarnessAntigravity,
		ToolCalls: []client.ToolCallState{
			{
				ToolCallID: "tc-live-work",
				Seq:        1,
				TurnID:     "t-shuttle",
				Name:       "bash",
				Kind:       "execute",
				Input:      json.RawMessage(`{"command":"go test ./..."}`),
				Status:     "running",
				Timestamp:  baseTS,
			},
			{
				ToolCallID: "tc-sub-live",
				Seq:        2,
				TurnID:     "t-shuttle",
				Name:       "invoke_subagent",
				Kind:       "subagent",
				Input:      json.RawMessage(`{"TypeName":"research","Role":"Motion Verifier","Prompt":"Inspect shuttle settle."}`),
				Output:     "Shuttle bridge verified.",
				Status:     "running",
				Timestamp:  baseTS,
			},
		},
		Content: "Running verification...",
		Done:    false,
	}
	populateMessageActivity(msg)

	peerMsg := &timelineMessage{
		ID:     951,
		MsgKey: "peer-shuttle-probe",
		Role:   protocol.RoleSystem,
		PeerCard: &timelinePeerCard{
			MessageID:        "pm-shuttle-1",
			Direction:        client.PeerDirectionIncoming,
			Kind:             protocol.PeerMsgAnswer,
			FromHarness:      protocol.HarnessCodex,
			FromBranch:       "worker-a",
			FromTitle:        "Worker A",
			ToHarness:        protocol.HarnessAntigravity,
			ToBranch:         "coord",
			ToTitle:          "Coordinator",
			Summary:          "Bridge ready",
			Body:             "Completed route verification.",
			CreatedAt:        baseTS,
		},
		Done: true,
	}
	th.Messages = []*timelineMessage{
		{ID: 949, MsgKey: "u-shuttle", Role: protocol.RoleUser, Content: "Verify shuttle", Done: true},
		msg,
		peerMsg,
	}
	app.focusedMsgIdx = 1
	app.notifyTimeline()

	tt := ui.NewTesterWith(app.View, 1380, 860, ui.TesterOptions{Now: baseTS})
	settleTesterIdle(t, tt, "shuttle-boot")

	// 1. WorkLog + Subagent transition from running -> done/reported -> triggers 340ms Selvedge & Shuttle settle sweep.
	msg.ToolCalls[0].Status = "done"
	msg.ToolCalls[0].Output = "ok"
	msg.ToolCalls[1].Status = "done"
	msg.Done = true
	populateMessageActivity(msg)
	app.notifyTimeline()
	tt.Frame()
	if !tt.FrameRequested() {
		t.Fatal("expected 340ms Selvedge & Shuttle settle sweep pending when worklog & subagent settle")
	}
	tt.Advance(60 * time.Millisecond)
	midSettleImg := cloneRGBA(tt.Image())
	settleTesterIdle(t, tt, "shuttle-worklog-subagent-settle")
	settledImg := cloneRGBA(tt.Image())
	if imageRGBAEqual(midSettleImg, settledImg) {
		t.Fatal("expected Selvedge & Shuttle settle sweep pixels to progress before settling")
	}

	// 2. Open Colleague Ledger drawer -> triggers 340ms handoff bridge shuttle sweep & settles idle.
	if err := tt.Click("Motion Verifier"); err != nil {
		t.Fatalf("open colleague ledger: %v", err)
	}
	if !tt.FrameRequested() {
		t.Fatal("expected Colleague Ledger handoff bridge shuttle sweep pending")
	}
	tt.Advance(60 * time.Millisecond)
	midBridgeImg := cloneRGBA(tt.Image())
	settleTesterIdle(t, tt, "shuttle-collab-bridge")
	settledBridgeImg := cloneRGBA(tt.Image())
	if imageRGBAEqual(midBridgeImg, settledBridgeImg) {
		t.Fatal("expected Colleague Ledger shuttle bridge pixels to progress over 340ms sweep")
	}

	// 3. Collapse ledger & expand Peer Card -> triggers 340ms peer route bridge shuttle sweep & settles idle.
	if err := tt.Click("Motion Verifier"); err != nil {
		t.Fatalf("collapse colleague ledger: %v", err)
	}
	settleTesterIdle(t, tt, "shuttle-collab-collapse")

	var peerToggleAcc ui.AccessInfo
	foundPeer := false
	for _, acc := range tt.AccessAll() {
		if acc.Role == ui.RoleButton && bytes.Contains([]byte(acc.Name), []byte("worker-a")) {
			peerToggleAcc = acc
			foundPeer = true
			break
		}
	}
	if !foundPeer {
		t.Fatal("expected accessible peer card toggle button")
	}
	tt.ClickAt(ui.Point{X: peerToggleAcc.Bounds.X + peerToggleAcc.Bounds.W*0.5, Y: peerToggleAcc.Bounds.Y + peerToggleAcc.Bounds.H*0.5})
	if !tt.FrameRequested() {
		t.Fatal("expected Peer Route bridge shuttle sweep pending")
	}
	settleTesterIdle(t, tt, "shuttle-peer-route-bridge")

	// 4. ReduceMotion: reopening ledger & re-settling skips spatial shuttle sweep and settles immediately.
	tt.SetReduceMotion(true)
	if err := tt.Click("Motion Verifier"); err != nil {
		t.Fatalf("collapse colleague ledger under ReduceMotion: %v", err)
	}
	settleTesterIdle(t, tt, "shuttle-ledger-close-rm")
	if err := tt.Click("Motion Verifier"); err != nil {
		t.Fatalf("reopen colleague ledger under ReduceMotion: %v", err)
	}
	settleTesterIdle(t, tt, "shuttle-ledger-open-rm")
	assertZeroReactiveHygiene(t, tt, "selvedge-shuttle-motion")
}
